import { Link } from "@tanstack/react-router";

import type { Record as RecordMessage } from "../gen/horizon/v1/resources_pb";
import { isDemo, isoOf, kindOf, stateOf, when } from "../lib/format";
import { useShellSearch } from "../shell/search";

/** RecordTable lists records: title, kind, state, and when each changed. */
export function RecordTable({ records, caption }: { records: RecordMessage[]; caption: string }) {
  const search = useShellSearch();
  return (
    <table className="rows">
      <caption className="visually-hidden">{caption}</caption>
      <thead>
        <tr>
          <th scope="col">Title</th>
          <th scope="col">Kind</th>
          <th scope="col">State</th>
          <th scope="col">Changed</th>
        </tr>
      </thead>
      <tbody>
        {records.map((r) => {
          const state = stateOf(r);
          return (
            <tr key={r.id} className={search.record === r.id ? "selected" : undefined} aria-current={search.record === r.id ? "true" : undefined}>
              <td className="title">
                <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: r.id })}>
                  {r.title}
                </Link>
                {isDemo(r.externalKeys) ? <span className="demo-tag">demo</span> : null}
              </td>
              <td className="kind">{kindOf(r)}</td>
              <td>
                <span className={`state ${state.replaceAll(" ", "-")}`}>{state}</span>
                {r.archived ? <span className="state">archived</span> : null}
              </td>
              <td className="when">
                <time dateTime={isoOf(r.meta?.updatedAt)}>{when(r.meta?.updatedAt)}</time>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

/** Loading holds the layout while a list loads, inventing no totals. */
export function Loading() {
  return (
    <div aria-busy="true" aria-label="Loading">
      <div className="loading-row" style={{ width: "62%" }} />
      <div className="loading-row" style={{ width: "48%" }} />
      <div className="loading-row" style={{ width: "55%" }} />
    </div>
  );
}

/** Problem says what failed, when there is nothing loaded to show instead. */
export function Problem({ operation, error }: { operation: string; error: Error }) {
  return (
    <div className="problem" role="alert">
      <p>
        <strong>{operation} failed.</strong> {error.message}
      </p>
      <p className="muted">Nothing was changed.</p>
    </div>
  );
}
