import { useQuery } from "@connectrpc/connect-query";

import { ClientKind } from "../../gen/horizon/v1/resources_pb";
import { ActorKind, ProvenanceOrigin, ResourceType, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { enumName } from "../../lib/format";

/**
 * Provenance keeps apart who wrote the record, the client the change came
 * through, and whom its content is attributed to (docs/adrs/003, and
 * docs/domain-model.md §1), with its origin and sources.
 */
export function Provenance({ record }: { record: RecordMessage }) {
  const changeset = useQuery(
    HorizonService.method.getChangeSet,
    record.meta?.changesetId ? { id: record.meta.changesetId } : undefined,
    { enabled: Boolean(record.meta?.changesetId) },
  );
  const p = record.provenance;
  const client = changeset.data?.changeset?.client;
  return (
    <section className="detail-section" aria-labelledby="provenance-heading">
      <h3 id="provenance-heading">Provenance</h3>
      <dl className="facts">
        <dt>Last written by</dt>
        <dd>{record.meta?.writer?.displayName ?? "unknown"}</dd>
        <dt>Through</dt>
        <dd>
          {client ? `${enumName(ClientKind, client.kind)}${client.label ? ` (${client.label})` : ""}` : changeset.isError ? "not known" : "…"}
        </dd>
        <dt>Attributed to</dt>
        <dd>
          {p?.attributedTo?.name ? (
            <>
              {p.attributedTo.name} <span className="muted">({enumName(ActorKind, p.attributedTo.kind) || "not stated"})</span>
            </>
          ) : (
            <span className="muted">not stated</span>
          )}
        </dd>
        <dt>Origin</dt>
        <dd>{p ? enumName(ProvenanceOrigin, p.origin) || "not stated" : "not stated"}</dd>
        {p?.explanation ? (
          <>
            <dt>Explanation</dt>
            <dd>{p.explanation}</dd>
          </>
        ) : null}
        <dt>Sources</dt>
        <dd>
          {p && p.sources.length > 0 ? (
            <ul className="plain-list">
              {p.sources.map((s) => (
                <li key={`${s.referenceId}:${String(s.referenceRevision)}`}>
                  <SourceLabel id={s.referenceId} locator={s.locator} />
                </li>
              ))}
            </ul>
          ) : (
            <span className="muted">none</span>
          )}
        </dd>
      </dl>
    </section>
  );
}

/** SourceLabel names a cited reference by its label, showing its URI as text. */
export function SourceLabel({ id, locator }: { id: string; locator: string }) {
  const ref = useQuery(HorizonService.method.getResource, { selector: { case: "ref", value: { type: ResourceType.REFERENCE, id } } });
  const r = ref.data?.resource?.resource;
  if (r?.case !== "reference") return <span className="muted">{ref.isError ? `a reference that is not available (${id})` : "…"}</span>;
  return (
    <>
      {r.value.label || r.value.uri} <span className="muted">{r.value.uri}{locator ? ` · ${locator}` : ""}</span>
    </>
  );
}
