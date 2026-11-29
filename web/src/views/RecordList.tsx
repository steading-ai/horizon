import { useNavigate } from "@tanstack/react-router";

import { Loading, Problem, RecordTable } from "../components/RecordTable";
import { searchFor } from "../lib/scope";
import type { ScopedRecords } from "./scoped";

/**
 * RecordList shows a scoped list in each of its states (docs/ux.md §6):
 * loading, failed, a scope that is gone, empty with the way out of the
 * scope, or a table with the route to the next page.
 */
export function RecordList({ list, caption, empty }: { list: ScopedRecords; caption: string; empty: string }) {
  const navigate = useNavigate();
  const toGlobal = () => void navigate({ to: ".", search: (prev) => searchFor({ kind: "global" }, prev) });
  if (list.isPending) return <Loading />;
  if (list.scopeGone) {
    return (
      <div className="problem" role="alert">
        <p>
          <strong>This area is not available.</strong> It may have been removed, or the link names one this instance never held.
        </p>
        <p>
          <button type="button" className="button" onClick={toGlobal}>
            Show everything instead
          </button>
        </p>
      </div>
    );
  }
  if (!list.records) return list.error ? <Problem operation="Listing records" error={list.error} /> : null;
  if (list.records.length === 0) {
    return (
      <p className="muted">
        {empty}{" "}
        {list.scope.kind !== "global" ? (
          <button type="button" className="link-button" onClick={toGlobal}>
            Show every scope
          </button>
        ) : null}
      </p>
    );
  }
  return (
    <>
      <RecordTable records={list.records} caption={caption} />
      {list.hasMore ? (
        <p className="truncated">
          Showing the first {list.records.length}.{" "}
          <button type="button" className="link-button" onClick={list.more} disabled={list.isFetchingMore}>
            {list.isFetchingMore ? "Loading…" : "Show more"}
          </button>
        </p>
      ) : null}
    </>
  );
}
