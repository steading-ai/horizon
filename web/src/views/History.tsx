import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useId } from "react";

import { Loading, Problem } from "../components/RecordTable";
import { ClientKind, ResourceType, type ChangeEntry, type ChangeSet } from "../gen/horizon/v1/resources_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { enumName, isoOf, when } from "../lib/format";
import { scopeOf, toScopeMessage } from "../lib/scope";
import { useShellSearch } from "../shell/search";
import { tagsOf } from "./Activity";
import { SourceLabel } from "./record/Provenance";
import { actorText, EndpointName } from "./record/support";
import { RecordTitle } from "./record/useRecord";

export interface HistorySearch {
  /** tag keeps ChangeSets that wrote a contribution carrying every one of these tags. */
  tag?: string[];
}

/** historySearchOf keeps the well-formed tag filter. */
export function historySearchOf(raw: Record<string, unknown>): HistorySearch {
  const tags = Array.isArray(raw.tag) ? raw.tag.filter((t): t is string => typeof t === "string" && t !== "") : tagsOf(typeof raw.tag === "string" ? raw.tag : "");
  return tags.length > 0 ? { tag: tags } : {};
}

/** entryKind says what an entry records, as docs/ux.md §4 asks. */
function entryKind(e: ChangeEntry): string {
  const m = e.mutation;
  if (m.startsWith("supersede_")) return "a supersession, the earlier one kept";
  if (m === "add_contribution") return "a contribution, a historical record";
  if (m === "record_decision") return "a decision";
  if (m === "record_assessment") return "an assessment";
  if (m.includes("relation")) return "a relation";
  if (m.includes("placement")) return "a roadmap placement";
  if (m.startsWith("transition_") || m === "adopt_possibility") return "a state change";
  if (m.startsWith("archive_") || m.startsWith("restore_")) return "a change of visibility";
  if (m.startsWith("create_")) return "a new resource";
  return "a current edit";
}

/** mutationText is a mutation's name as words: update_record is "update record". */
function mutationText(m: string): string {
  return m.replaceAll("_", " ");
}

/**
 * History lists the ChangeSets of the scope, newest first, each once with
 * the changes inside it: who signed in and wrote it, and through which
 * client, kept apart from anyone a change attributes its content to; and
 * what kind of entry each change is (docs/ux.md §4). A tag filter keeps
 * the ChangeSets that wrote contributions carrying it.
 */
export function History() {
  const shell = useShellSearch();
  const filters = historySearchOf(useSearch({ strict: false }));
  const navigate = useNavigate();
  const id = useId();
  const scope = scopeOf(shell);
  const tags = filters.tag ?? [];
  const q = useInfiniteQuery(
    HorizonService.method.listChanges,
    // The first page starts below the largest cursor there can be: the newest.
    { scope: toScopeMessage(scope), contributionTags: tags, newestFirst: true, pageSize: 20, beforeCursor: 9_223_372_036_854_775_807n },
    {
      pageParamKey: "beforeCursor",
      getNextPageParam: (last) => (last.hasMore ? last.nextCursor : undefined),
    },
  );
  const changes = q.data?.pages.flatMap((p) => p.changesets) ?? [];
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          History
        </h1>
        <p>What was changed in this scope, newest first, one ChangeSet at a time: who wrote it and through what, apart from whom it is attributed to.</p>
      </div>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          const v = new FormData(e.currentTarget).get("tag");
          const next = tagsOf(typeof v === "string" ? v : "");
          void navigate({ to: ".", search: (prev) => ({ ...prev, tag: next.length > 0 ? next : undefined }) });
        }}
      >
        <div className="field">
          <label htmlFor={`${id}-tag`}>Contribution tags</label>
          <input id={`${id}-tag`} name="tag" className="input" key={tags.join("\u0000")} defaultValue={tags.join(", ")} placeholder="mode:decide" />
        </div>
        <button type="submit" className="button">
          Filter
        </button>
        {tags.length > 0 ? (
          <button type="button" className="link-button" onClick={() => void navigate({ to: ".", search: (prev) => ({ ...prev, tag: undefined }) })}>
            Show every ChangeSet
          </button>
        ) : null}
      </form>
      {q.isPending ? <Loading /> : null}
      {q.isError ? <Problem operation="Reading the history" error={q.error} /> : null}
      {q.data && changes.length === 0 ? <p className="muted">Nothing in this scope has been written{tags.length > 0 ? " with those tags" : ""}.</p> : null}
      <ol className="changesets">
        {changes.map((c) => (
          <ChangeSetItem key={c.id} changeset={c} />
        ))}
      </ol>
      {q.hasNextPage ? (
        <p className="truncated">
          The {changes.length} newest are shown.{" "}
          <button type="button" className="link-button" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
            {q.isFetchingNextPage ? "Loading…" : "Show earlier ones"}
          </button>
        </p>
      ) : null}
    </section>
  );
}

function ChangeSetItem({ changeset: c }: { changeset: ChangeSet }) {
  const client = c.client ? [enumName(ClientKind, c.client.kind), c.client.label].filter(Boolean).join(" · ") : "";
  return (
    <li className="changeset">
      <p className="row-head">
        <span className="num muted">#{String(c.sequence)}</span> <strong>{mutationText(c.procedure.replace(/([a-z])([A-Z])/g, "$1_$2").toLowerCase())}</strong>{" "}
        <time className="muted" dateTime={isoOf(c.committedAt)}>
          {when(c.committedAt)}
        </time>
      </p>
      <p className="row-fact">
        <span className="fact-label">Written by</span> {c.writer?.displayName || "an unnamed principal"} <span className="muted">(signed in)</span>
        {client ? (
          <>
            {" "}
            <span className="fact-label">through</span> {client}
          </>
        ) : null}
      </p>
      {c.rationale ? <p className="row-fact">{c.rationale}</p> : null}
      {c.sources.length > 0 ? (
        <p className="row-fact muted">
          Sources:{" "}
          {c.sources.map((s, i) => (
            <span key={i}>
              {i > 0 ? "; " : ""}
              <SourceLabel id={s.referenceId} locator={s.locator} />
            </span>
          ))}
        </p>
      ) : null}
      <ul className="plain-list entries">
        {c.entries.map((e) => (
          <EntryItem key={`${String(e.mutationIndex)}:${e.resource?.id ?? ""}`} entry={e} />
        ))}
      </ul>
    </li>
  );
}

function EntryItem({ entry: e }: { entry: ChangeEntry }) {
  const ref = e.resource;
  return (
    <li>
      <span className="muted">{entryKind(e)}:</span> {mutationText(e.mutation)} <Subject entry={e} />
      {ref ? <span className="muted">{`, revision ${String(e.revision)}`}</span> : null}
      {e.reason ? <span className="muted">{` — ${e.reason}`}</span> : null}
      <Attributed entry={e} />
    </li>
  );
}

/** Subject names what an entry changed, as a link to its record where it has one. */
function Subject({ entry: e }: { entry: ChangeEntry }) {
  const ref = e.resource;
  const needs = ref !== undefined && ref.type !== ResourceType.RECORD && ref.type !== ResourceType.AREA;
  const res = useQuery(
    HorizonService.method.getResource,
    ref ? { selector: { case: "ref", value: ref }, revision: e.revision } : undefined,
    { enabled: needs },
  );
  if (!ref) return null;
  if (ref.type === ResourceType.RECORD) return <RecordPage id={ref.id} />;
  if (ref.type === ResourceType.AREA) return <span>an area</span>;
  const r = res.data?.resource?.resource;
  if (r?.case === "relation") {
    return (
      <>
        from {r.value.source ? <EndpointName type={r.value.source.type} id={r.value.source.id} /> : "?"} to{" "}
        {r.value.target ? <EndpointName type={r.value.target.type} id={r.value.target.id} /> : "?"}
      </>
    );
  }
  if (r?.case === "decision") {
    return (
      <>
        “{r.value.choice}”, about{" "}
        {r.value.affectedRecordIds.map((id, i) => (
          <span key={id}>
            {i > 0 ? "; " : ""}
            <RecordPage id={id} />
          </span>
        ))}
      </>
    );
  }
  const recordId =
    r?.case === "contribution" ? r.value.recordId : r?.case === "assessment" ? r.value.outcomeId : r?.case === "placement" ? r.value.subjectId : undefined;
  return recordId ? (
    <>
      on <RecordPage id={recordId} />
    </>
  ) : (
    <span className="muted">{enumName(ResourceType, ref.type)}</span>
  );
}

/** RecordPage links to a record's own page, so going back returns here. */
function RecordPage({ id }: { id: string }) {
  return (
    <Link to="/records/$recordId" params={{ recordId: id }} search={(prev) => ({ ...prev, record: undefined })}>
      <RecordTitle id={id} />
    </Link>
  );
}

/** writesContent reports whether an entry wrote content someone may be credited with, rather than moving or arranging it. */
function writesContent(e: ChangeEntry): boolean {
  return /^(create_|add_|record_|supersede_|update_)/.test(e.mutation) && e.resource?.type !== ResourceType.AREA && e.resource?.type !== ResourceType.PLACEMENT;
}

/** Attributed says whom the content an entry wrote is attributed to, when it says: a claim, apart from the writer. */
function Attributed({ entry: e }: { entry: ChangeEntry }) {
  const ref = e.resource;
  const res = useQuery(
    HorizonService.method.getResource,
    ref ? { selector: { case: "ref", value: ref }, revision: e.revision } : undefined,
    { enabled: ref !== undefined && writesContent(e) },
  );
  if (!writesContent(e)) return null;
  const r = res.data?.resource?.resource;
  const p =
    r?.case === "record" || r?.case === "contribution" || r?.case === "assessment" || r?.case === "relation" || r?.case === "reference"
      ? r.value.provenance
      : r?.case === "decision"
        ? r.value.provenance
        : undefined;
  const maker = r?.case === "decision" ? r.value.decisionMaker : undefined;
  if (!p?.attributedTo?.name && !maker?.name) return null;
  return (
    <span className="attributed">
      {p?.attributedTo?.name ? ` · attributed to ${actorText(p.attributedTo)}` : ""}
      {maker?.name ? ` · decided by ${actorText(maker)}` : ""}
    </span>
  );
}
