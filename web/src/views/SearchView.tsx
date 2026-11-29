import { useQuery } from "@connectrpc/connect-query";
import { Link } from "@tanstack/react-router";

import { Loading, Problem } from "../components/RecordTable";
import { ResourceType } from "../gen/horizon/v1/resources_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { enumName } from "../lib/format";
import { scopeOf, toScopeMessage } from "../lib/scope";
import { useShellSearch } from "../shell/search";

/** SearchView runs the header's query in the URL's scope. */
export function SearchView() {
  const search = useShellSearch();
  const q = search.q ?? "";
  const scope = scopeOf(search);
  const hits = useQuery(HorizonService.method.search, q ? { query: q, scope: toScopeMessage(scope), pageSize: 50 } : undefined, { enabled: q !== "" });
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Search
        </h1>
        <p>{q ? <>Results for “{q}” in this scope.</> : "Search titles, bodies, contributions, decisions, and references from the header."}</p>
      </div>
      {hits.isPending && q ? <Loading /> : null}
      {hits.isError && !hits.data ? <Problem operation="Searching" error={hits.error} /> : null}
      {hits.data ? (
        hits.data.hits.length === 0 ? (
          <p className="muted">Nothing matches.</p>
        ) : (
          <ol className="tree" aria-label="Results">
            {hits.data.hits.map((h) => (
              <li key={`${String(h.resource?.type)}:${h.resource?.id ?? ""}`} style={{ padding: "8px 0", borderBottom: "1px solid var(--border)" }}>
                {h.resource?.type === ResourceType.RECORD ? (
                  <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: h.resource?.id })}>
                    <strong>{h.title}</strong>
                  </Link>
                ) : (
                  <strong>{h.title}</strong>
                )}{" "}
                <span className="muted">{enumName(ResourceType as unknown as Record<number, string>, h.resource?.type ?? 0)}</span>
                {h.matches.map((m) => (
                  <p key={m.field} className="muted" style={{ fontSize: "var(--text-sm)" }}>
                    {m.field}: {m.excerpt}
                  </p>
                ))}
              </li>
            ))}
          </ol>
        )
      ) : null}
    </section>
  );
}
