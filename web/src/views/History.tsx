import { useQuery } from "@connectrpc/connect-query";

import { Loading, Problem } from "../components/RecordTable";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { isoOf, when } from "../lib/format";

/** History lists the latest ChangeSets, newest first. */
export function History() {
  const head = useQuery(HorizonService.method.getChangeHead, {});
  const after = head.data ? (head.data.cursor > 50n ? head.data.cursor - 50n : 0n) : undefined;
  const changes = useQuery(HorizonService.method.listChanges, after === undefined ? undefined : { afterCursor: after, pageSize: 50 }, {
    enabled: after !== undefined,
  });
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          History
        </h1>
        <p>The ChangeSets committed most recently in every scope, by whom and through what.</p>
      </div>
      {head.isPending || (changes.isPending && after !== undefined) ? <Loading /> : null}
      {head.isError && !head.data ? <Problem operation="Reading the change head" error={head.error} /> : null}
      {changes.data ? (
        changes.data.changesets.length === 0 ? (
          <p className="muted">Nothing has been written yet.</p>
        ) : (
          <table className="rows">
            <caption className="visually-hidden">Recent ChangeSets</caption>
            <thead>
              <tr>
                <th scope="col">#</th>
                <th scope="col">What</th>
                <th scope="col">Writer</th>
                <th scope="col">Through</th>
                <th scope="col">Committed</th>
              </tr>
            </thead>
            <tbody>
              {[...changes.data.changesets].reverse().map((c) => (
                <tr key={c.id}>
                  <td className="num kind">{c.sequence.toString()}</td>
                  <td>
                    {c.procedure}
                    {c.rationale ? <span className="muted"> — {c.rationale}</span> : null}
                  </td>
                  <td>{c.writer?.displayName}</td>
                  <td className="kind">{c.client?.label || "unlabeled client"}</td>
                  <td className="when">
                    <time dateTime={isoOf(c.committedAt)}>{when(c.committedAt)}</time>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      ) : null}
    </section>
  );
}
