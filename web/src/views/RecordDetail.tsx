import { useQuery } from "@connectrpc/connect-query";

import { Loading, Problem } from "../components/RecordTable";
import { ResourceType } from "../gen/horizon/v1/resources_pb";
import { Link } from "@tanstack/react-router";

import { HorizonService } from "../gen/horizon/v1/service_pb";
import { searchFor } from "../lib/scope";
import { isDemo, isoOf, kindOf, stateOf, when } from "../lib/format";
import { useAreas } from "../shell/areas";

/** useRecord reads one record, current. */
export function useRecord(id: string) {
  return useQuery(HorizonService.method.getResource, { selector: { case: "ref", value: { type: ResourceType.RECORD, id } } });
}

/**
 * AreaNames names a record's areas, each a link that selects it as the
 * scope. An area the list does not hold, such as an archived one, is named
 * by its ID.
 */
function AreaNames({ ids }: { ids: string[] }) {
  const areas = useAreas();
  return (
    <ul>
      {ids.map((id) => {
        const name = areas.entries?.find((e) => e.area?.id === id)?.area?.name;
        return (
          <li key={id}>
            <Link to="." search={(prev) => searchFor({ kind: "area", areaId: id, descendants: false }, prev)}>
              {name ?? id}
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

/** RecordDetail is a record's content: the shared destination from every view. */
export function RecordDetail({ id, headingLevel }: { id: string; headingLevel: 1 | 2 }) {
  const res = useRecord(id);
  if (res.isPending) return <Loading />;
  if (res.isError && !res.data) return <Problem operation="Reading the record" error={res.error} />;
  const r = res.data.resource?.resource;
  if (r?.case !== "record") return <p className="muted">Not a record.</p>;
  const rec = r.value;
  const Heading = headingLevel === 1 ? "h1" : "h2";
  return (
    <article aria-labelledby="record-title">
      <p className="muted">
        {kindOf(rec)} · <span className={`state ${stateOf(rec).replaceAll(" ", "-")}`}>{stateOf(rec)}</span>
        {rec.archived ? <span className="state">archived</span> : null}
        {isDemo(rec.externalKeys) ? <span className="demo-tag">demo</span> : null}
      </p>
      <Heading id="record-title" className="detail-title">
        {rec.title}
      </Heading>
      <dl className="facts">
        <dt>Revision</dt>
        <dd className="num">{rec.meta?.revision.toString()}</dd>
        <dt>Changed</dt>
        <dd>
          <time dateTime={isoOf(rec.meta?.updatedAt)}>{when(rec.meta?.updatedAt)}</time>
          {rec.meta?.writer ? <span className="muted"> by {rec.meta.writer.displayName}</span> : null}
        </dd>
        <dt>Created</dt>
        <dd>
          <time dateTime={isoOf(rec.meta?.createdAt)}>{when(rec.meta?.createdAt)}</time>
        </dd>
        <dt>Areas</dt>
        <dd>{rec.areaIds.length === 0 ? <span className="muted">Unassigned</span> : <AreaNames ids={rec.areaIds} />}</dd>
        {rec.tags.length > 0 ? (
          <>
            <dt>Tags</dt>
            <dd>{rec.tags.join(", ")}</dd>
          </>
        ) : null}
      </dl>
      {rec.body ? <div className="body">{rec.body}</div> : <p className="muted">No body.</p>}
    </article>
  );
}
