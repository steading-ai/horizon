import { useInfiniteQuery } from "@connectrpc/connect-query";
import { useEffect } from "react";
import { Link } from "@tanstack/react-router";

import { RecordKind, RelationKind, ResourceType, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { stateOf } from "../../lib/format";
import { useRelations } from "./Relations";

/**
 * useAdvancing is the strategies that advance an outcome, in a stable order
 * by title, which ranks nothing: every page of its relations and of the
 * strategies is read, and a read that fails says so.
 */
export function useAdvancing(outcomeId: string): { strategies: RecordMessage[] | undefined; error: Error | null } {
  const relations = useRelations(outcomeId);
  const ids = (relations.data?.relations ?? [])
    .filter((r) => !r.removed && r.kind === RelationKind.ADVANCES && r.target?.id === outcomeId && r.source?.type === ResourceType.RECORD)
    .map((r) => r.source?.id ?? "");
  const listed = useInfiniteQuery(
    HorizonService.method.listRecords,
    { kinds: [RecordKind.STRATEGY], pageSize: 200, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined, enabled: ids.length > 0 },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isError } = listed;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage]);
  const error = relations.error ?? listed.error;
  if (error) return { strategies: undefined, error };
  if (!relations.data) return { strategies: undefined, error: null };
  if (ids.length === 0) return { strategies: [], error: null };
  if (!listed.data || hasNextPage) return { strategies: undefined, error: null };
  const strategies = listed.data.pages
    .flatMap((p) => p.records)
    .filter((r) => ids.includes(r.id))
    .sort((a, b) => a.title.localeCompare(b.title));
  return { strategies, error: null };
}

/**
 * OutcomeStrategies lists the strategies advancing an outcome, each
 * navigable on its own, with the route to compare them side by side.
 */
export function OutcomeStrategies({ record }: { record: RecordMessage }) {
  const { strategies, error } = useAdvancing(record.id);
  return (
    <section className="detail-section" aria-labelledby="strategies-heading">
      <div className="section-head">
        <h3 id="strategies-heading">Strategies</h3>
        {strategies && strategies.length >= 2 ? (
          <Link to="/compare" search={(prev) => ({ ...prev, record: undefined, outcome: record.id })}>
            Compare the {strategies.length} side by side
          </Link>
        ) : null}
      </div>
      {error ? <p className="error-text">The strategies could not be read: {error.message}</p> : null}
      {strategies?.length === 0 ? <p className="muted">No strategy advances this outcome yet. That is a valid state: an outcome needs no invented approach.</p> : null}
      <ul className="plain-list">
        {strategies?.map((s) => (
          <li key={s.id}>
            <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: s.id })}>
              {s.title}
            </Link>{" "}
            <span className={`state ${stateOf(s).replaceAll(" ", "-")}`}>{stateOf(s)}</span>
            {s.payload.case === "strategy" ? <p className="row-fact muted">{s.payload.value.approach}</p> : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
