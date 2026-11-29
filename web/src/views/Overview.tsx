import { skipToken, useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";

import { CreateDialog, type CreateKind } from "../components/CreateDialog";
import { Loading, Problem } from "../components/RecordTable";
import { ArchiveFilter, ContextSection, HorizonService } from "../gen/horizon/v1/service_pb";
import { arrange, type Direction, type Roadmap } from "../lib/direction";
import { OutcomeState, StrategyState } from "../gen/horizon/v1/resources_pb";
import { scopeOf, scopeParams, toScopeMessage, type Scope } from "../lib/scope";
import { useShellSearch } from "../shell/search";
import { CommitmentRow, DecisionRow, ExplorationRow, OutcomeRow, StrategyRow } from "./overview/Rows";
import { RecordList } from "./RecordList";
import { useScopedRecords } from "./scoped";

/** overviewSections are what the overview reads from one context snapshot. */
const overviewSections = [
  ContextSection.OUTCOMES,
  ContextSection.STRATEGIES,
  ContextSection.COMMITMENTS,
  ContextSection.ASSESSMENTS,
  ContextSection.DECISIONS,
  ContextSection.INQUIRIES,
  ContextSection.POSSIBILITIES,
];

/** recentDecisions is how many decisions the overview lists before pointing to the return context. */
const recentDecisions = 5;

/** returnLabel names the return-context action for a scope. */
export function returnLabel(scope: Scope): string {
  switch (scope.kind) {
    case "area":
      return "Return to this area";
    case "unassigned":
      return "Return to the records in no area";
    default:
      return "Return to everything";
  }
}

/**
 * Overview recovers the current direction in the scope: what is pursued,
 * which approaches are selected, what is actually committed, and what has
 * changed, all from one context read and the scope's roadmap (docs/ux.md
 * §1 and §4). An instance with nothing in it yet invites a first step
 * instead (§6).
 */
export function Overview() {
  const search = useShellSearch();
  const scope = scopeOf(search);
  const recent = useScopedRecords([], 8);
  // An instance is empty only when it holds nothing at all, archived or not.
  const anyRecord = useQuery(HorizonService.method.listRecords, { archive: ArchiveFilter.INCLUDE, pageSize: 1 });
  const anyArea = useQuery(HorizonService.method.listAreas, { archive: ArchiveFilter.INCLUDE, pageSize: 1 });
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  const most = caps.data?.limits?.maxPageSize;
  const context = useQuery(
    HorizonService.method.getContext,
    most === undefined ? undefined : { scope: toScopeMessage(scope), sections: overviewSections, budget: { maxItemsPerSection: most, maxCharsPerItem: 600 } },
    { enabled: most !== undefined && !recent.scopeGone },
  );
  const roadmap = useWholeRoadmap(scope, most, !recent.scopeGone);
  const [creating, setCreating] = useState<CreateKind | null>(null);

  const empty = scope.kind === "global" && anyRecord.data?.records.length === 0 && anyArea.data?.areas.length === 0;
  const direction = context.data && (roadmap.data || roadmap.isError) ? arrange(context.data, roadmap.data, scope.kind !== "unassigned") : undefined;

  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Overview
        </h1>
        <p>What you are pursuing, which approaches you chose, what is committed, and what changed, in this scope.</p>
        {!empty && !recent.scopeGone ? (
          <p>
            <Link to="/context" search={scopeParams(search)} className="button">
              {returnLabel(scope)}
            </Link>
          </p>
        ) : null}
      </div>
      {empty ? (
        <div className="empty">
          <h2>Nothing here yet</h2>
          <p>Start with an area to organize by, an outcome you want to achieve or maintain, or an inquiry you are working through.</p>
          <div className="actions">
            <button type="button" className="button" onClick={() => { setCreating("area"); }}>
              Create an area
            </button>
            <button type="button" className="button" onClick={() => { setCreating("outcome"); }}>
              Create an outcome
            </button>
            <button type="button" className="button" onClick={() => { setCreating("inquiry"); }}>
              Create an inquiry
            </button>
          </div>
          <p className="muted">
            To look around first, load the fictional demo with <code>horizon demo seed</code>. It is labeled as demo content wherever it appears, and leaves anything of yours untouched.
          </p>
        </div>
      ) : recent.scopeGone ? (
        <RecordList list={recent} caption="Records changed most recently in this scope" empty="" />
      ) : (
        <>
          {direction ? (
            <DirectionSections direction={direction} />
          ) : context.isError ? (
            <Problem operation="Reading the current direction" error={context.error} />
          ) : (
            <Loading />
          )}
          {roadmap.isError && direction ? (
            <p className="truncated">The roadmap could not be read, so pins and placements are not shown, and records keep the order they were last changed in.</p>
          ) : null}
          <div className="section">
            <h2>Recently changed</h2>
            <RecordList list={recent} caption="Records changed most recently in this scope" empty="No records in this scope." />
          </div>
        </>
      )}
      {creating ? <CreateDialog initialKind={creating} onClose={() => { setCreating(null); }} /> : null}
    </section>
  );
}

/**
 * useWholeRoadmap reads a scope's roadmap to its last page, since its order,
 * pins, and advances links are only right whole. The unassigned scope has
 * no roadmap; the global one still orders and relates its records.
 */
function useWholeRoadmap(scope: Scope, pageSize: number | undefined, enabled: boolean): { data: Roadmap | undefined; isError: boolean } {
  const q = useInfiniteQuery(
    HorizonService.method.getRoadmap,
    pageSize === undefined || !enabled ? skipToken : { scope: toScopeMessage(scope.kind === "unassigned" ? { kind: "global" } : scope), pageSize, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isError } = q;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage]);
  const pages = q.data?.pages;
  const data = useMemo(
    () => (pages && !hasNextPage ? { entries: pages.flatMap((p) => p.entries), sequencing: pages.flatMap((p) => p.sequencing) } : undefined),
    [pages, hasNextPage],
  );
  return { data, isError };
}

/** Omitted says how many items a section's budget left out, when it left any. */
function Omitted({ count }: { count: number | undefined }) {
  if (!count) return null;
  return <p className="truncated">{count === 1 ? "One more is" : `${count} more are`} not shown here: the read's budget left them out.</p>;
}

function DirectionSections({ direction: d }: { direction: Direction }) {
  const decisions = d.decisions.slice(0, recentDecisions);
  const earlier = d.decisions.length - decisions.length + (d.omitted[ContextSection.DECISIONS] ?? 0);
  return (
    <>
      {d.pinned.length > 0 ? (
        <section className="section" aria-labelledby="pinned-title">
          <h2 id="pinned-title">Pinned direction</h2>
          <ul className="direction">
            {d.pinned.map((r) =>
              r.payload.case === "outcome" ? <OutcomeRow key={r.id} direction={d} record={r} /> : <StrategyRow key={r.id} direction={d} record={r} />,
            )}
          </ul>
        </section>
      ) : null}
      <section className="section" aria-labelledby="pursuing-title">
        <h2 id="pursuing-title">Pursuing outcomes</h2>
        {d.pursuing.length === 0 ? (
          <p className="muted">
            {d.pinned.some((r) => r.payload.case === "outcome" && r.payload.value.state === OutcomeState.PURSUING)
              ? "No pursuing outcome beyond those pinned above."
              : "No outcome is being pursued in this scope."}
          </p>
        ) : (
          <ul className="direction">
            {d.pursuing.map((r) => (
              <OutcomeRow key={r.id} direction={d} record={r} />
            ))}
          </ul>
        )}
        {d.considered.length > 0 ? (
          <>
            <h3>Proposed or paused</h3>
            <ul className="direction">
              {d.considered.map((r) => (
                <OutcomeRow key={r.id} direction={d} record={r} />
              ))}
            </ul>
          </>
        ) : null}
        <Omitted count={d.omitted[ContextSection.OUTCOMES]} />
      </section>
      <section className="section" aria-labelledby="approaches-title">
        <h2 id="approaches-title">Selected approaches</h2>
        {d.strategies.length === 0 ? (
          <p className="muted">
            {d.pinned.some((r) => r.payload.case === "strategy" && r.payload.value.state === StrategyState.SELECTED)
              ? "No selected strategy beyond those pinned above."
              : "No strategy is selected in this scope."}
          </p>
        ) : (
          <ul className="direction">
            {d.strategies.map((r) => (
              <StrategyRow key={r.id} direction={d} record={r} />
            ))}
          </ul>
        )}
        <Omitted count={d.omitted[ContextSection.STRATEGIES]} />
      </section>
      <section className="section" aria-labelledby="investments-title">
        <h2 id="investments-title">Active investments</h2>
        {d.active.length === 0 ? (
          <p className="muted">No commitment is active in this scope. A proposed commitment is not an investment until it is activated.</p>
        ) : (
          <ul className="direction">
            {d.active.map((r) => (
              <CommitmentRow key={r.id} direction={d} record={r} />
            ))}
          </ul>
        )}
        {d.paused.length > 0 ? (
          <>
            <h3>Paused</h3>
            <ul className="direction">
              {d.paused.map((r) => (
                <CommitmentRow key={r.id} direction={d} record={r} />
              ))}
            </ul>
          </>
        ) : null}
        <Omitted count={d.omitted[ContextSection.COMMITMENTS]} />
      </section>
      <section className="section" aria-labelledby="decisions-title">
        <h2 id="decisions-title">Recent decisions</h2>
        {decisions.length === 0 ? (
          <p className="muted">No decision is recorded about records in this scope.</p>
        ) : (
          <ul className="direction">
            {decisions.map((x) => (
              <DecisionRow key={x.id} direction={d} decision={x} />
            ))}
          </ul>
        )}
        {earlier > 0 ? <p className="truncated">{earlier === 1 ? "One earlier decision is" : `${earlier} earlier decisions are`} in the return context.</p> : null}
      </section>
      {d.inquiries.length + d.possibilities.length > 0 ? (
        <details className="section exploration">
          <summary>
            <h2>Exploration</h2>
            <span className="muted">
              {" "}
              {count(d.inquiries.length, "inquiry", "inquiries")} and {count(d.possibilities.length, "possibility", "possibilities")}, kept for considering, not for finishing
            </span>
          </summary>
          <ul className="direction">
            {[...d.inquiries, ...d.possibilities].map((r) => (
              <ExplorationRow key={r.id} record={r} />
            ))}
          </ul>
          <Omitted count={(d.omitted[ContextSection.INQUIRIES] ?? 0) + (d.omitted[ContextSection.POSSIBILITIES] ?? 0)} />
        </details>
      ) : null}
    </>
  );
}

function count(n: number, one: string, many: string): string {
  return `${n === 0 ? "no" : String(n)} ${n === 1 ? one : many}`;
}
