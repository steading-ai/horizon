import { createClient } from "@connectrpc/connect";
import { skipToken, useInfiniteQuery, useQuery, useTransport } from "@connectrpc/connect-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useId, useState } from "react";

import { Loading, Problem } from "../components/RecordTable";
import { RecordKind, ResourceType, type Resource, type ResourceRef } from "../gen/horizon/v1/resources_pb";
import { ArchiveFilter, Direction, HorizonService, type TraversalNode, type TraverseResponse } from "../gen/horizon/v1/service_pb";
import { enumName } from "../lib/format";
import { stateOptions } from "../lib/states";
import { scopeOf, toScopeMessage } from "../lib/scope";
import { useShellSearch } from "../shell/search";
import { EndpointName } from "./record/support";

export interface SearchViewSearch {
  q?: string;
  /** types keeps hits of these resource types. */
  types?: string[];
  /** kinds keeps records of these kinds. */
  kinds?: string[];
  /** states keeps records in these states, by name; it applies when one kind is chosen, whose states they are. */
  states?: string[];
  /** archived also finds archived resources. */
  archived?: boolean;
}

const typeNames = ["record", "contribution", "decision", "assessment", "reference"] as const;
const typeValues: Record<(typeof typeNames)[number], ResourceType> = {
  record: ResourceType.RECORD,
  contribution: ResourceType.CONTRIBUTION,
  decision: ResourceType.DECISION,
  assessment: ResourceType.ASSESSMENT,
  reference: ResourceType.REFERENCE,
};
const kindNames = ["interest", "inquiry", "possibility", "outcome", "strategy", "commitment"] as const;
const kindValues: Record<(typeof kindNames)[number], RecordKind> = {
  interest: RecordKind.INTEREST,
  inquiry: RecordKind.INQUIRY,
  possibility: RecordKind.POSSIBILITY,
  outcome: RecordKind.OUTCOME,
  strategy: RecordKind.STRATEGY,
  commitment: RecordKind.COMMITMENT,
};

/** searchFiltersOf keeps the well-formed filters of a URL's search. */
export function searchFiltersOf(raw: Record<string, unknown>): Omit<SearchViewSearch, "q"> {
  const pick = <T extends string>(v: unknown, allowed: readonly T[]) => (Array.isArray(v) ? v.filter((x): x is T => typeof x === "string" && (allowed as readonly string[]).includes(x)) : []);
  const types = pick(raw.types, typeNames);
  const kinds = pick(raw.kinds, kindNames);
  const states = Array.isArray(raw.states) ? raw.states.filter((x): x is string => typeof x === "string" && /^[a-z_]+$/.test(x)) : [];
  return {
    ...(types.length ? { types } : {}),
    ...(kinds.length ? { kinds } : {}),
    ...(states.length ? { states } : {}),
    ...(raw.archived === true ? { archived: true } : {}),
  };
}

/**
 * SearchView runs the header's query in the URL's scope with typed
 * filters, shows where each hit matched, finds a resource by a URI (the
 * query) or a namespaced external key, and opens a record's neighborhood,
 * saying when a bound cut it short (docs/ux.md §2 and §6).
 */
export function SearchView() {
  const shell = useShellSearch();
  const filters = searchFiltersOf(useSearch({ strict: false }));
  const navigate = useNavigate();
  const q = shell.q ?? "";
  const scope = scopeOf(shell);
  const types = (filters.types ?? []) as (typeof typeNames)[number][];
  const kinds = (filters.kinds ?? []) as (typeof kindNames)[number][];
  // Kinds and states filter records, so they apply only while no other
  // type is asked for; a state is one kind's, so it needs one kind.
  const onlyRecords = types.every((t) => t === "record");
  const kind = kinds.length === 1 ? kinds[0] : undefined;
  const chosenStates = kind ? stateOptions(kind).filter((o) => (filters.states ?? []).includes(o.name)) : [];
  const hits = useInfiniteQuery(
    HorizonService.method.search,
    q
      ? {
          query: q,
          scope: toScopeMessage(scope),
          types: types.map((t) => typeValues[t]),
          kinds: onlyRecords ? kinds.map((k) => kindValues[k]) : [],
          states: onlyRecords ? chosenStates.map((o) => o.state) : [],
          archive: filters.archived ? ArchiveFilter.INCLUDE : ArchiveFilter.EXCLUDE,
          pageSize: 50,
          pageToken: "",
        }
      : skipToken,
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const results = hits.data?.pages.flatMap((p) => p.hits) ?? [];
  const archivedExcluded = hits.data?.pages.some((p) => p.archivedExcluded) ?? false;
  const filtered = types.length > 0 || kinds.length > 0 || (filters.states ?? []).length > 0 || filters.archived === true;
  const [around, setAround] = useState<string | null>(null);
  const toggle = (key: "types" | "kinds" | "states", value: string, on: boolean) => {
    const now = (key === "types" ? types : key === "kinds" ? kinds : (filters.states ?? []));
    const next = on ? [...now, value] : now.filter((x) => x !== value);
    const recordsOnly = key !== "types" || next.every((t) => t === "record");
    void navigate({
      to: ".",
      search: (prev) => ({
        ...prev,
        [key]: next.length > 0 ? next : undefined,
        // A non-record type, or another kind, leaves the record filters meaningless.
        ...(!recordsOnly ? { kinds: undefined, states: undefined } : {}),
        ...(key === "kinds" ? { states: undefined } : {}),
      }),
    });
  };
  const clear = () => void navigate({ to: ".", search: (prev) => ({ ...prev, types: undefined, kinds: undefined, states: undefined, archived: undefined }) });
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Search
        </h1>
        <p>{q ? <>Results for “{q}” in this scope, by relevance to the words; nothing here ranks importance.</> : "Search titles, bodies, contributions, decisions, and references from the header. A URI finds the reference that holds it."}</p>
      </div>
      <fieldset className="filters choice">
        <legend>Find</legend>
        {typeNames.map((t) => (
          <label key={t} className="toggle">
            <input type="checkbox" checked={types.includes(t)} onChange={(e) => { toggle("types", t, e.target.checked); }} />
            {t}s
          </label>
        ))}
      </fieldset>
      <fieldset className="filters choice" disabled={!onlyRecords}>
        <legend>Records of kind{onlyRecords ? "" : " (only when finding records alone)"}</legend>
        {kindNames.map((k) => (
          <label key={k} className="toggle">
            <input type="checkbox" checked={kinds.includes(k)} onChange={(e) => { toggle("kinds", k, e.target.checked); }} />
            {k}
          </label>
        ))}
      </fieldset>
      {onlyRecords && kind ? (
        <fieldset className="filters choice">
          <legend>{`In state (${kind})`}</legend>
          {stateOptions(kind).map((o) => (
            <label key={o.name} className="toggle">
              <input type="checkbox" checked={(filters.states ?? []).includes(o.name)} onChange={(e) => { toggle("states", o.name, e.target.checked); }} />
              {o.name.replaceAll("_", " ")}
            </label>
          ))}
        </fieldset>
      ) : null}
      <label className="toggle">
        <input
          type="checkbox"
          checked={filters.archived === true}
          onChange={(e) => void navigate({ to: ".", search: (prev) => ({ ...prev, archived: e.target.checked ? true : undefined }) })}
        />
        Include archived resources
      </label>
      <KeyLookup />
      {hits.isPending && q ? <Loading /> : null}
      {hits.isError ? <Problem operation="Searching" error={hits.error} /> : null}
      {hits.data ? (
        results.length === 0 ? (
          <p className="muted">
            Nothing matches in {scope.kind === "global" ? "any area" : scope.kind === "unassigned" ? "the records in no area" : "this area"}
            {filtered ? " with these filters" : ""}.{" "}
            {filtered ? (
              <button type="button" className="link-button" onClick={clear}>
                Clear the filters
              </button>
            ) : null}
          </p>
        ) : (
          <ol className="direction" aria-label="Results">
            {results.map((h) => {
              const ref = h.resource;
              const key = `${String(ref?.type)}:${ref?.id ?? ""}`;
              return (
                <li key={key} className="direction-row">
                  <p className="row-head">
                    {ref?.type === ResourceType.RECORD ? (
                      <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: ref.id })}>
                        {h.title}
                      </Link>
                    ) : (
                      <strong>{h.title}</strong>
                    )}{" "}
                    <span className="row-kind">{ref?.type === ResourceType.RECORD ? enumName(RecordKind, h.kind) : enumName(ResourceType, ref?.type ?? 0)}</span>
                    {ref && ref.type !== ResourceType.RECORD ? (
                      <span className="muted">
                        {" "}
                        · <EndpointName type={ref.type} id={ref.id} />
                      </span>
                    ) : null}
                  </p>
                  {h.matches.map((m) => (
                    <p key={m.field} className="row-fact muted">
                      <span className="fact-label">{m.field}:</span> {m.excerpt}
                    </p>
                  ))}
                  {ref?.type === ResourceType.RECORD ? (
                    <button
                      type="button"
                      className="link-button"
                      aria-expanded={around === ref.id}
                      onClick={() => {
                        setAround(around === ref.id ? null : ref.id);
                      }}
                    >
                      {around === ref.id ? "Hide its neighborhood" : "Show its neighborhood"}
                      <span className="visually-hidden"> of {h.title}</span>
                    </button>
                  ) : null}
                  {ref && around === ref.id ? <Neighborhood start={ref} /> : null}
                </li>
              );
            })}
          </ol>
        )
      ) : null}
      {archivedExcluded ? <p className="truncated">Archived resources are left out; include them above to search them too.</p> : null}
      {hits.hasNextPage ? (
        <p className="truncated">
          The first {results.length} results are shown.{" "}
          <button type="button" className="link-button" disabled={hits.isFetchingNextPage} onClick={() => void hits.fetchNextPage()}>
            {hits.isFetchingNextPage ? "Loading…" : "Show more"}
          </button>
        </p>
      ) : null}
    </section>
  );
}

/** KeyLookup finds the one resource that holds an exact namespaced external key. */
function KeyLookup() {
  const id = useId();
  const transport = useTransport();
  const [found, setFound] = useState<{ resource?: Resource | undefined } | null>(null);
  const [error, setError] = useState("");
  const look = async (type: string, namespace: string, key: string) => {
    setError("");
    setFound(null);
    try {
      const res = await createClient(HorizonService, transport).lookupExternalKey({ type: typeValues[type as (typeof typeNames)[number]], namespace, key });
      setFound({ resource: res.resource });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };
  const ref = refOf(found?.resource);
  return (
    <details className="key-lookup">
      <summary>Find by an external key</summary>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const s = (n: string) => {
            const v = f.get(n);
            return typeof v === "string" ? v.trim() : "";
          };
          void look(s("type"), s("namespace"), s("key"));
        }}
      >
        <div className="field">
          <label htmlFor={`${id}-type`}>Type</label>
          <select id={`${id}-type`} name="type" className="input" defaultValue="record">
            {typeNames.map((t) => (
              <option key={t} value={t}>
                {t}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor={`${id}-ns`}>Namespace</label>
          <input id={`${id}-ns`} name="namespace" className="input" required />
        </div>
        <div className="field">
          <label htmlFor={`${id}-key`}>Key</label>
          <input id={`${id}-key`} name="key" className="input" required />
        </div>
        <button type="submit" className="button">
          Find
        </button>
      </form>
      {error ? (
        <p className="error-text" role="alert">
          Not found: {error}
        </p>
      ) : null}
      {ref ? (
        <p role="status">
          Found: <EndpointName type={ref.type} id={ref.id} />
        </p>
      ) : null}
    </details>
  );
}

const refTypes: Record<NonNullable<Resource["resource"]["case"]>, ResourceType> = {
  area: ResourceType.AREA,
  record: ResourceType.RECORD,
  reference: ResourceType.REFERENCE,
  contribution: ResourceType.CONTRIBUTION,
  decision: ResourceType.DECISION,
  assessment: ResourceType.ASSESSMENT,
  relation: ResourceType.RELATION,
  placement: ResourceType.PLACEMENT,
  allocation: ResourceType.ALLOCATION,
  changeset: ResourceType.CHANGESET,
};

/** refOf is a resource's typed reference. */
function refOf(res: Resource | undefined): ResourceRef | undefined {
  const r = res?.resource;
  if (!r?.case) return undefined;
  return { type: refTypes[r.case], id: r.value.id } as ResourceRef;
}

/** neighborhoodNodes is how many resources one step of a neighborhood reads before it says it was cut short. */
const neighborhoodNodes = 25;

/**
 * Neighborhood walks a record's relations a step out, bounded, and says
 * when a bound or an area boundary left something out; continuing walks on
 * from where it stopped. It never implies the shown neighborhood is whole.
 */
function Neighborhood({ start }: { start: ResourceRef }) {
  const transport = useTransport();
  const [walks, setWalks] = useState<TraverseResponse[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  // Continuing walks on from the frontier with twice the room each time,
  // up to the service's bound: the frontier's links were not followed, so
  // the same room would read the same neighbors again.
  const walk = async (from: ResourceRef[]) => {
    setBusy(true);
    setError("");
    try {
      const room = Math.min(neighborhoodNodes * 2 ** walks.length, caps.data?.limits?.maxTraverseNodes ?? neighborhoodNodes);
      const res = await createClient(HorizonService, transport).traverse({ start: from, direction: Direction.BOTH, maxDepth: 1, maxNodes: room });
      setWalks((w) => [...w, res]);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };
  // The first step is walked once the neighborhood opens, and again only
  // for another record: a refresh of the results must not undo a walk.
  const { type: startType, id: startId } = start;
  useEffect(() => {
    let live = true;
    void createClient(HorizonService, transport)
      .traverse({ start: [{ type: startType, id: startId }], direction: Direction.BOTH, maxDepth: 1, maxNodes: neighborhoodNodes })
      .then(
        (res) => {
          if (live) setWalks([res]);
        },
        (err: unknown) => {
          if (live) setError(err instanceof Error ? err.message : String(err));
        },
      );
    return () => {
      live = false;
    };
  }, [startType, startId, transport]);
  const seen = new Map<string, TraversalNode>();
  for (const w of walks) for (const n of w.nodes) {
    const ref = refOf(n.resource);
    if (ref) seen.set(`${String(ref.type)}:${ref.id}`, n);
  }
  const last = walks.at(-1);
  const t = last?.truncation;
  return (
    <div className="neighborhood">
      {error ? <p className="error-text">The neighborhood could not be read: {error}</p> : null}
      <ul className="plain-list">
        {[...seen.entries()]
          .filter(([k]) => k !== `${String(ResourceType.RECORD)}:${start.id}`)
          .map(([k, n]) => {
            const ref = refOf(n.resource);
            if (!ref) return null;
            return (
              <li key={k}>
                <EndpointName type={ref.type} id={ref.id} /> <span className="muted">{enumName(ResourceType, ref.type)}</span>
              </li>
            );
          })}
      </ul>
      {last && seen.size <= 1 ? <p className="muted">Nothing is related to it.</p> : null}
      {t?.truncated ? (
        <p className="truncated" role="note" aria-live="polite">
          This is not the whole neighborhood:{" "}
          {[
            t.limitsReached.includes("max_nodes") ? `it stopped at ${String(last?.nodes.length ?? 0)} resources` : "",
            t.limitsReached.includes("max_links") ? "it stopped at its link bound" : "",
            t.limitsReached.includes("max_depth") ? "it went one step out" : "",
            t.excludedNeighbors > 0 ? `${String(t.excludedNeighbors)} neighbors beyond were not read` : "",
            t.boundaryExcluded > 0 ? `${String(t.boundaryExcluded)} lie outside the area boundary` : "",
          ]
            .filter(Boolean)
            .join("; ")}
          .{" "}
          {t.frontier.length > 0 ? (
            <button type="button" className="link-button" disabled={busy} onClick={() => void walk(t.frontier)}>
              {busy ? "Reading…" : "Continue from where it stopped"}
            </button>
          ) : null}
        </p>
      ) : null}
    </div>
  );
}
