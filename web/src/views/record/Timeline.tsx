import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { useInfiniteQuery, useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { RecordPatchSchema } from "../../gen/horizon/v1/mutations_pb";
import { ClientKind, ResourceType, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService, type HistoryEntry } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { enumName, isoOf, stateOf, when } from "../../lib/format";
import { announce } from "../../shell/announce";
import { useAreas } from "../../shell/areas";
import { draftOf, fieldValue, labels, patchOf, paths } from "./model";

/** readable is a draft value as a person reads it. */
function readable(v: unknown): string {
  if (v === undefined || v === null || v === "") return "empty";
  if (Array.isArray(v)) {
    const items: unknown[] = v;
    if (items.length === 0) return "empty";
    return items.map((x) => (x && typeof x === "object" ? Object.values(x).filter((y) => typeof y === "string" && y !== "").join(" ") : readable(x))).join("; ");
  }
  if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") return String(v);
  return JSON.stringify(v);
}

/** Difference is one thing a revision changed, before and after. */
interface Difference {
  label: string;
  before: string;
  after: string;
}

/**
 * differences are what changed between two versions of a record, field by
 * field as the editor knows them, plus its state, areas, and visibility:
 * the service names changed fields at the top of the message, so a
 * payload edit and a state change would otherwise read the same.
 */
export function differences(before: RecordMessage, after: RecordMessage, areaName: (id: string) => string): Difference[] {
  const b = draftOf(before);
  const a = draftOf(after);
  const out: Difference[] = [];
  for (const p of paths) {
    const x = fieldValue(b, p);
    const y = fieldValue(a, p);
    if (JSON.stringify(x) !== JSON.stringify(y)) out.push({ label: labels[p], before: readable(x), after: readable(y) });
  }
  if (stateOf(before) !== stateOf(after)) out.push({ label: "State", before: stateOf(before) || "none", after: stateOf(after) || "none" });
  const areas = (r: RecordMessage) => [...r.areaIds].sort().map(areaName).join(", ") || "none";
  if (areas(before) !== areas(after)) out.push({ label: "Areas", before: areas(before), after: areas(after) });
  if (before.archived !== after.archived) out.push({ label: "Archived", before: before.archived ? "yes" : "no", after: after.archived ? "yes" : "no" });
  return out;
}

const recordOf = (e: HistoryEntry, side: "before" | "after") => {
  const r = e[side]?.resource;
  return r?.case === "record" ? r.value : undefined;
};

/**
 * Timeline lists a record's revisions, newest first, each with the
 * ChangeSet that wrote it and what changed, before and after; and restores
 * an earlier revision's content as a new revision, through the normal
 * revision check, so nothing in between is lost (docs/ux.md §4).
 */
export function Timeline({ record }: { record: RecordMessage }) {
  const [open, setOpen] = useState(false);
  return (
    <section className="detail-section" aria-labelledby="timeline-heading">
      <div className="section-head">
        <h3 id="timeline-heading">History</h3>
        <button
          type="button"
          className="link-button"
          aria-expanded={open}
          onClick={() => {
            setOpen(!open);
          }}
        >
          {open ? "Hide revisions" : `Show its ${String(record.meta?.revision ?? 0n)} revisions`}
        </button>
      </div>
      {open ? <Revisions record={record} /> : null}
    </section>
  );
}

function Revisions({ record }: { record: RecordMessage }) {
  const q = useInfiniteQuery(
    HorizonService.method.getResourceHistory,
    { ref: { type: ResourceType.RECORD, id: record.id }, pageSize: 50, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const entries = [...(q.data?.pages.flatMap((p) => p.entries) ?? [])].sort((a, b) => Number(b.revision - a.revision));
  if (q.isError) return <p className="error-text">The history could not be read: {q.error.message}</p>;
  if (!q.data) return <p className="muted">Reading…</p>;
  return (
    <>
      <ol className="plain-list revisions">
        {entries.map((e) => (
          <Revision key={String(e.revision)} entry={e} record={record} />
        ))}
      </ol>
      {q.hasNextPage ? (
        <button type="button" className="link-button" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {q.isFetchingNextPage ? "Loading…" : "Show more revisions"}
        </button>
      ) : null}
    </>
  );
}

function Revision({ entry: e, record }: { entry: HistoryEntry; record: RecordMessage }) {
  const queryClient = useQueryClient();
  const update = useMutation(HorizonService.method.updateRecord);
  const areas = useAreas();
  const [failure, setFailure] = useState<Failure | null>(null);
  const areaName = (id: string) => areas.entries?.find((x) => x.area?.id === id)?.area?.name ?? "an archived area";
  const before = recordOf(e, "before");
  const after = recordOf(e, "after");
  const c = e.changeset;
  const current = e.revision === (record.meta?.revision ?? 0n);
  const client = c?.client ? [enumName(ClientKind, c.client.kind), c.client.label].filter(Boolean).join(" · ") : "";

  const restore = async () => {
    if (!after) return;
    setFailure(null);
    // What differs from the current version, set back to this revision's
    // values: the record's content only; its state moves by its own
    // transitions, and its areas by their editor.
    const p = patchOf(record, draftOf(record), draftOf(after));
    if (!p) {
      announce("Nothing to restore: the content already matches. State and areas are not restored here.");
      return;
    }
    const send = (patch: MessageInitShape<typeof RecordPatchSchema>) =>
      update.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: {
          recordId: record.id,
          expectedRevision: record.meta?.revision ?? 0n,
          patch,
          updateMask: { paths: p.update },
          ...(p.clear.length > 0 ? { clearMask: { paths: p.clear } } : {}),
        },
        rationale: `Restored the content of revision ${String(e.revision)}`,
      });
    // A restored criterion keeps the identity it had then, so assessments
    // of it still line up; the service refuses an identity reused for a
    // different meaning, and then the criteria go without theirs.
    const old = after.payload.case === "outcome" ? after.payload.value.criteria : [];
    const restoresCriteria = p.update.includes("outcome.criteria");
    const withOldIds = create(RecordPatchSchema, p.patch);
    if (restoresCriteria && withOldIds.payload.case === "outcome") withOldIds.payload.value.criteria = old;
    try {
      try {
        await send(withOldIds);
      } catch (err) {
        if (!restoresCriteria || failureOf(err).reason !== "local_id_reused") throw err;
        await send(p.patch);
      }
      announce(`Restored the content of revision ${String(e.revision)} as a new revision; the revisions since stay in its history.`);
      await queryClient.invalidateQueries();
    } catch (err) {
      setFailure(failureOf(err));
      // Show the version it is now, so the refusal can be read against it.
      await queryClient.invalidateQueries();
    }
  };

  return (
    <li className="revision">
      <p className="row-head">
        <strong>Revision {String(e.revision)}</strong>
        {current ? <span className="state">current</span> : null}
        <time className="muted" dateTime={isoOf(c?.committedAt)}>
          {when(c?.committedAt)}
        </time>
      </p>
      <p className="row-fact muted">
        Written by {c?.writer?.displayName || "an unnamed principal"} (signed in){client ? `, through ${client}` : ""}
        {c?.rationale ? ` — ${c.rationale}` : ""}
      </p>
      {before && after && differences(before, after, areaName).length > 0 ? (
        <table className="rows compare">
          <caption className="visually-hidden">{`What revision ${String(e.revision)} changed`}</caption>
          <thead>
            <tr>
              <th scope="col">Field</th>
              <th scope="col">Before</th>
              <th scope="col">After</th>
            </tr>
          </thead>
          <tbody>
            {differences(before, after, areaName).map((d) => (
              <tr key={d.label}>
                <th scope="row">{d.label}</th>
                <td data-label="Before">{d.before}</td>
                <td data-label="After">{d.after}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <p className="row-fact muted">{before ? "Nothing a person edits changed." : "Created."}</p>
      )}
      {!current && after ? (
        <button type="button" className="link-button" disabled={update.isPending} onClick={() => void restore()}>
          Restore this version&apos;s content<span className="visually-hidden"> (revision {String(e.revision)})</span>
        </button>
      ) : null}
      {!current && after ? <p className="field-hint">Its fields come back as a new revision; its state and areas stay as they are now.</p> : null}
      {failure ? (
        <p className="error-text" role="alert">
          Not restored: {failure.message} The revisions above now show the record as it is; read them, then restore again if it still applies.
        </p>
      ) : null}
    </li>
  );
}
