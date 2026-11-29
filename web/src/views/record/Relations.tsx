import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useMemo, useState } from "react";

import { RelationKind, ResourceType, type Record as RecordMessage, type Relation } from "../../gen/horizon/v1/resources_pb";
import { Direction, HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { isoOf, kindOf, when } from "../../lib/format";
import { allowedKinds, phrases } from "../../lib/relations";
import { announce } from "../../shell/announce";
import { Attribution, EndpointName, focusById, RecordPicker, useFormToggle } from "./support";
import { useRecord } from "./useRecord";

/**
 * useRelations reads every relation of a record, retracted ones too, since
 * their history stays visible: every page, so nothing is silently missing.
 * data is undefined until the last page is in.
 */
export function useRelations(recordId: string): { data: { relations: Relation[]; nextPageToken: string } | undefined; isError: boolean; error: Error | null } {
  const q = useInfiniteQuery(
    HorizonService.method.listRelations,
    { endpoint: { type: ResourceType.RECORD, id: recordId }, direction: Direction.BOTH, includeRemoved: true, pageSize: 200, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isError } = q;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage]);
  const pages = q.data?.pages;
  const data = useMemo(() => (pages && !hasNextPage ? { relations: pages.flatMap((p) => p.relations), nextPageToken: "" } : undefined), [pages, hasNextPage]);
  return { data, isError, error: q.error };
}

/** outgoing reports whether a relation starts at the record shown; a symmetric one reads the same either way. */
function outgoing(r: Relation, recordId: string): boolean {
  return r.source?.type === ResourceType.RECORD && r.source.id === recordId;
}

/** other is the end of a relation that is not the record shown. */
function other(r: Relation, recordId: string) {
  return outgoing(r, recordId) ? r.target : r.source;
}

/**
 * Relations lists a record's semantic relations, incoming and outgoing,
 * grouped by kind, each with its rationale and provenance; adds one of
 * only the kinds the server allows between the two ends; and retracts one
 * while keeping it visible as retracted (docs/domain-model.md §8).
 * Relations from references are listed with the references.
 */
export function Relations({ record }: { record: RecordMessage }) {
  const list = useRelations(record.id);
  const { open: addOpen, opener: addOpener, show: showAdd, hide: hideAdd } = useFormToggle();
  const all = (list.data?.relations ?? []).filter((r) => other(r, record.id)?.type !== ResourceType.REFERENCE);
  const active = all.filter((r) => !r.removed);
  const retracted = all.filter((r) => r.removed);
  const groups = new Map<string, { label: string; relations: Relation[] }>();
  for (const r of [...active].sort((a, b) => a.kind - b.kind)) {
    const out = outgoing(r, record.id) || r.kind === RelationKind.RELATES_TO;
    const key = `${String(r.kind)}:${out ? "out" : "in"}`;
    const g = groups.get(key) ?? { label: out ? phrases[r.kind].out : phrases[r.kind].in, relations: [] };
    g.relations.push(r);
    groups.set(key, g);
  }
  return (
    <section className="detail-section" aria-labelledby="relations-heading">
      <div className="section-head">
        <h3 id="relations-heading" tabIndex={-1}>
          Relations
        </h3>
        {!addOpen ? (
          <button ref={addOpener} type="button" className="link-button" onClick={showAdd}>
            Add a relation
          </button>
        ) : null}
      </div>
      {addOpen ? <AddRelation record={record} onDone={hideAdd} /> : null}
      {!list.data && !list.isError ? <p className="muted">Loading…</p> : null}
      {list.error ? <p className="error-text">The relations could not be read: {list.error.message}</p> : null}
      {list.data && active.length === 0 ? <p className="muted">No relation to another record.</p> : null}
      {[...groups.values()].map((g) => (
        <div key={g.label} className="relation-group">
          <h4>{g.label}</h4>
          <ul className="plain-list">
            {g.relations.map((r) => (
              <RelationItem key={r.id} relation={r} recordId={record.id} />
            ))}
          </ul>
        </div>
      ))}
      {retracted.length > 0 ? (
        <details className="retracted">
          <summary>Retracted ({retracted.length})</summary>
          <ul className="plain-list">
            {retracted.map((r) => (
              <RelationItem key={r.id} relation={r} recordId={record.id} />
            ))}
          </ul>
        </details>
      ) : null}
      {list.data?.nextPageToken ? (
        <p className="truncated">
          This record has more relations than one read lists; the first 200 are shown. The CLI&apos;s <code>horizon relation list</code> pages through them all.
        </p>
      ) : null}
    </section>
  );
}

function RelationItem({ relation: r, recordId }: { relation: Relation; recordId: string }) {
  const end = other(r, recordId);
  const queryClient = useQueryClient();
  const remove = useMutation(HorizonService.method.removeRelation);
  const { open: confirmOpen, opener: confirmOpener, show: showConfirm, hide: hideConfirm } = useFormToggle();
  const [reason, setReason] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  const id = useId();
  const retract = async () => {
    setFailure(null);
    try {
      await remove.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: { relationId: r.id, expectedRevision: r.meta?.revision ?? 0n, reason },
      });
      announce("Relation retracted. It stays in the record's history.");
      await queryClient.invalidateQueries();
      // The relation moves to the retracted list, so focus goes to the section.
      focusById("relations-heading");
    } catch (err) {
      setFailure(failureOf(err));
    }
  };
  return (
    <li className={r.removed ? "relation removed" : "relation"}>
      {r.removed ? <span className="state">retracted</span> : null}{" "}
      {r.removed ? <span className="muted">{outgoing(r, recordId) ? phrases[r.kind].out : phrases[r.kind].in} </span> : null}
      {end ? <EndpointName type={end.type} id={end.id} /> : null}
      {r.rationale ? <p className="row-fact">{r.rationale}</p> : null}
      <p className="row-fact muted">
        {r.removed ? (
          <>
            Retracted <time dateTime={isoOf(r.meta?.updatedAt)}>{when(r.meta?.updatedAt)}</time>
          </>
        ) : (
          <>
            Added <time dateTime={isoOf(r.meta?.createdAt)}>{when(r.meta?.createdAt)}</time>
          </>
        )}
        , <Attribution provenance={r.provenance} />
      </p>
      {!r.removed ? (
        confirmOpen ? (
          <form
            className="inline-form"
            onSubmit={(e) => {
              e.preventDefault();
              void retract();
            }}
          >
            <label htmlFor={`${id}-reason`}>Why retract it? (optional)</label>
            <input
              id={`${id}-reason`}
              className="input"
              // The form opened to be answered.
              autoFocus
              value={reason}
              onChange={(e) => {
                setReason(e.target.value);
              }}
            />
            <button type="submit" className="button" disabled={remove.isPending}>
              Retract
            </button>
            <button type="button" className="link-button" onClick={hideConfirm}>
              Keep it
            </button>
          </form>
        ) : (
          <button ref={confirmOpener} type="button" className="link-button" onClick={showConfirm}>
            Retract<span className="visually-hidden"> this relation</span>
          </button>
        )
      ) : null}
      {failure ? (
        <p className="error-text" role="alert">
          Not retracted: {failure.message}
        </p>
      ) : null}
    </li>
  );
}

export function AddRelation({ record, onDone }: { record: RecordMessage; onDone: () => void }) {
  const id = useId();
  const queryClient = useQueryClient();
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  const create = useMutation(HorizonService.method.createRelation);
  const [otherId, setOtherId] = useState("");
  const [fromHere, setFromHere] = useState(true);
  const [kind, setKind] = useState<RelationKind>(RelationKind.UNSPECIFIED);
  const [rationale, setRationale] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  const otherRead = useRecord(otherId || record.id);
  const otherRecord = otherId && otherRead.data?.resource?.resource.case === "record" ? otherRead.data.resource.resource.value : undefined;

  const here = { type: "record" as const, kind: kindOf(record) };
  const there = otherRecord ? { type: "record" as const, kind: kindOf(otherRecord) } : undefined;
  const rules = caps.data?.relationRules ?? [];
  const kinds = there ? (fromHere ? allowedKinds(rules, here, there) : allowedKinds(rules, there, here)) : [];
  const chosen = kinds.includes(kind) ? kind : RelationKind.UNSPECIFIED;

  const save = async () => {
    if (!otherId || chosen === RelationKind.UNSPECIFIED) return;
    setFailure(null);
    const me = { type: ResourceType.RECORD, id: record.id };
    const them = { type: ResourceType.RECORD, id: otherId };
    try {
      await create.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: { relation: { kind: chosen, source: fromHere ? me : them, target: fromHere ? them : me, rationale } },
      });
      announce("Relation added.");
      await queryClient.invalidateQueries();
      onDone();
    } catch (err) {
      setFailure(failureOf(err));
    }
  };

  return (
    <form
      className="support-form"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <RecordPicker exclude={record.id} value={otherId} onChange={setOtherId} label="The other record" />
      <fieldset className="choice" disabled={chosen === RelationKind.RELATES_TO}
        aria-describedby={chosen === RelationKind.RELATES_TO ? `${id}-dir-hint` : undefined}
      >
        <legend>Which way it runs</legend>
        <label className="toggle">
          <input type="radio" name={`${id}-dir`} checked={fromHere} onChange={() => { setFromHere(true); }} />
          From this record to the other
        </label>
        <label className="toggle">
          <input type="radio" name={`${id}-dir`} checked={!fromHere} onChange={() => { setFromHere(false); }} />
          From the other record to this one
        </label>
        {chosen === RelationKind.RELATES_TO ? (
          <p id={`${id}-dir-hint`} className="field-hint">
            Related to runs both ways, so its direction does not matter. Choose another relation to set one.
          </p>
        ) : null}
      </fieldset>
      <div className="field">
        <label htmlFor={`${id}-kind`}>Relation</label>
        <select
          id={`${id}-kind`}
          className="input"
          value={String(chosen)}
          disabled={!there}
          aria-describedby={`${id}-kind-hint`}
          onChange={(e) => {
            setKind(kinds.find((x) => String(x) === e.target.value) ?? RelationKind.UNSPECIFIED);
          }}
        >
          <option value={String(RelationKind.UNSPECIFIED)}>{there ? "Choose a relation" : "Choose the other record first"}</option>
          {kinds.map((k) => (
            <option key={k} value={String(k)}>
              {fromHere || k === RelationKind.RELATES_TO ? phrases[k].out : phrases[k].in}
            </option>
          ))}
        </select>
        <p id={`${id}-kind-hint`} className="field-hint">
          Only the relations allowed between a {here.kind} and {there ? `a ${there.kind}` : "the other record"}, in this direction, are offered.
        </p>
      </div>
      <div className="field">
        <label htmlFor={`${id}-why`}>Rationale (optional)</label>
        <textarea
          id={`${id}-why`}
          className="input"
          rows={2}
          value={rationale}
          onChange={(e) => {
            setRationale(e.target.value);
          }}
        />
      </div>
      {failure ? (
        <p className="error-text" role="alert">
          Not added: {failure.message}
        </p>
      ) : null}
      <div className="actions">
        <button type="submit" className="button primary" disabled={!otherId || chosen === RelationKind.UNSPECIFIED || create.isPending}>
          Add relation
        </button>
        <button type="button" className="link-button" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}
