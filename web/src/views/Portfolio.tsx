import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useId } from "react";

import { Loading, Problem } from "../components/RecordTable";
import {
  AllocationIntent,
  AuthorityKind,
  CommitmentState,
  ContributionKind,
  ResourceType,
  type Period,
  type Record as RecordMessage,
} from "../gen/horizon/v1/resources_pb";
import { HorizonService, type AllocationTotal, type PortfolioCommitment } from "../gen/horizon/v1/service_pb";
import { enumName, isDemo, isoOf, kindOf, stateOf, when } from "../lib/format";
import { scopeOf, toScopeMessage } from "../lib/scope";
import { useShellSearch } from "../shell/search";
import { Archived } from "./overview/Rows";
import { SourceLabel } from "./record/Provenance";
import { actorText, SourceDate } from "./record/support";
import { RecordLink } from "./record/useRecord";

export interface PortfolioSearch {
  /** states are the commitment states shown; active alone when absent. */
  states?: string[];
}

const stateNames = ["active", "proposed", "paused", "fulfilled", "withdrawn"] as const;
type StateName = (typeof stateNames)[number];
const stateValues: Record<StateName, CommitmentState> = {
  active: CommitmentState.ACTIVE,
  proposed: CommitmentState.PROPOSED,
  paused: CommitmentState.PAUSED,
  fulfilled: CommitmentState.FULFILLED,
  withdrawn: CommitmentState.WITHDRAWN,
};

/** portfolioSearchOf keeps the well-formed state filter. */
export function portfolioSearchOf(raw: Record<string, unknown>): PortfolioSearch {
  const states = (Array.isArray(raw.states) ? raw.states : []).filter((s): s is StateName => typeof s === "string" && (stateNames as readonly string[]).includes(s));
  return states.length > 0 ? { states } : {};
}

/**
 * amountText is an amount as stored, easier to read: the whole part
 * grouped by thousands, the fraction exactly as written, so 3000000 reads
 * 3,000,000 and 0.10 stays 0.10. Nothing is rounded, converted, or
 * normalized.
 */
export function amountText(amount: string): string {
  const [whole = "", fraction] = amount.split(".");
  // Leading zeros are part of what was stored; such a number is left as written.
  const grouped = whole.length > 1 && whole.startsWith("0") ? whole : whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  return fraction === undefined ? grouped : `${grouped}.${fraction}`;
}

/**
 * periodText is a period in UTC, its end exclusive, or the unspecified
 * period: a boundary at midnight as its date, any other with its time, so
 * the interval reads as stored.
 */
export function periodText(p: Period | undefined): string {
  const day = (ts: Timestamp) => {
    const iso = timestampDate(ts).toISOString();
    return iso.endsWith("T00:00:00.000Z") ? iso.slice(0, 10) : `${iso.slice(0, 16).replace("T", " ")}${iso.slice(16, 19) === ":00" ? "" : iso.slice(16, 19)}`;
  };
  if (!p || (!p.start && !p.end)) return "Unspecified period";
  if (p.start && p.end) return `${day(p.start)} to before ${day(p.end)} (UTC)`;
  if (p.start) return `from ${day(p.start)} (UTC), open-ended`;
  return `until before ${p.end ? day(p.end) : ""} (UTC)`;
}

function Amount({ amount, unit }: { amount: string | undefined; unit: string }) {
  if (amount === undefined || amount === "") return <span className="muted">amount unspecified (not unlimited) {unit}</span>;
  return (
    <span className="num">
      <data value={amount}>{amountText(amount)}</data> {unit}
    </span>
  );
}

/**
 * Portfolio lists commitments, active ones first and the others a filter
 * away, each with its target, scope, decision-maker, authority basis,
 * period or review condition, and allocations; and totals them by state,
 * resource, unit, intent, and exact effective period, as the service
 * partitions them, prorating, normalizing, and combining nothing
 * (docs/ux.md §4, docs/domain-model.md §6).
 */
export function Portfolio() {
  const shell = useShellSearch();
  const filters = portfolioSearchOf(useSearch({ strict: false }));
  const navigate = useNavigate();
  const id = useId();
  const scope = scopeOf(shell);
  const states: StateName[] = (filters.states as StateName[] | undefined) ?? ["active"];
  const q = useInfiniteQuery(
    HorizonService.method.getPortfolio,
    { scope: toScopeMessage(scope), states: states.map((s) => stateValues[s]), pageSize: 100, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isError } = q;
  // Totals are only right whole; every page is read.
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage]);
  const rows = q.data?.pages.flatMap((p) => p.commitments) ?? [];
  // Every page carries the totals over all the selected commitments.
  const totals = q.data?.pages[0]?.totals ?? [];
  const toggle = (s: StateName, on: boolean) => {
    const next = on ? [...new Set([...states, s])] : states.filter((x) => x !== s);
    if (next.length === 0) return;
    void navigate({ to: ".", search: (prev) => ({ ...prev, states: next.length === 1 && next[0] === "active" ? undefined : next }) });
  };

  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Portfolio
        </h1>
        <p>What has been committed, on what authority, and what is declared for it. Declared allocations are not reservations or live accounting.</p>
      </div>
      <fieldset className="filters choice" aria-describedby={`${id}-states`}>
        <legend>Commitments shown</legend>
        {stateNames.map((s) => (
          <label key={s} className="toggle">
            <input
              type="checkbox"
              checked={states.includes(s)}
              // At least one state is always shown.
              disabled={states.length === 1 && states[0] === s}
              onChange={(e) => {
                toggle(s, e.target.checked);
              }}
            />
            {s}
          </label>
        ))}
        <p id={`${id}-states`} className="field-hint">
          Archived commitments are always included and flagged, since archiving does not stop an investment.
        </p>
      </fieldset>
      {q.isPending ? <Loading /> : null}
      {q.isError ? <Problem operation={q.data ? "Reading the rest of the portfolio" : "Reading the portfolio"} error={q.error} /> : null}
      {q.data ? <Totals totals={totals} states={states} scope={scope.kind} /> : null}
      {q.data && hasNextPage ? (
        <p className="truncated">{isError ? "The commitments below are incomplete: a later page could not be read." : `Reading more commitments; ${String(rows.length)} so far.`}</p>
      ) : null}
      {q.data && rows.length === 0 ? <p className="muted">No commitment in {states.join(" or ")} state in this scope.</p> : null}
      <ul className="direction portfolio">
        {rows.map((c) => (c.commitment ? <CommitmentRow key={c.commitment.id} row={c} /> : null))}
      </ul>
    </section>
  );
}

function Totals({ totals, states, scope }: { totals: AllocationTotal[]; states: StateName[]; scope: string }) {
  return (
    <>
      {states.map((s) => {
        const of = totals.filter((t) => t.state === stateValues[s]);
        const titleId = `totals-${s}`;
        return (
          <section key={s} className="section" aria-labelledby={titleId}>
            <h2 id={titleId}>{s === "active" ? "Active investment" : `Declared for ${s} commitments`}</h2>
            {scope === "area" ? <p className="field-hint">An area&apos;s totals may overlap another area&apos;s; they are never added together.</p> : null}
            {of.length === 0 ? (
              <p className="muted">Nothing is declared.</p>
            ) : (
              <table className="rows totals">
                <caption className="visually-hidden">{`Totals for ${s} commitments, by resource, unit, intent, and effective period`}</caption>
                <thead>
                  <tr>
                    <th scope="col">Resource</th>
                    <th scope="col">Amount</th>
                    <th scope="col">As a</th>
                    <th scope="col">Effective period</th>
                    <th scope="col">Commitments</th>
                  </tr>
                </thead>
                <tbody>
                  {of.map((t, i) => (
                    <tr key={i}>
                      <td>{t.resource}</td>
                      <td>
                        {t.amount ? <Amount amount={t.amount} unit={t.unit} /> : <span className="muted">no amount specified, {t.unit}</span>}
                        {t.unspecifiedCount > 0 ? (
                          <span className="muted">{` · ${String(t.unspecifiedCount)} with no amount, not counted as unlimited`}</span>
                        ) : null}
                      </td>
                      <td data-label="As a">{enumName(AllocationIntent, t.intent)}</td>
                      <td data-label="Effective period">{periodText(t.effectivePeriod)}</td>
                      <td className="num" data-label="Commitments">{t.commitmentIds.length}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
        );
      })}
    </>
  );
}

function CommitmentRow({ row }: { row: PortfolioCommitment }) {
  const search = useShellSearch();
  const c = row.commitment as RecordMessage;
  if (c.payload.case !== "commitment") return null;
  const v = c.payload.value;
  const basis = v.authorityBasis;
  return (
    <li className={search.record === c.id ? "direction-row selected" : "direction-row"} aria-current={search.record === c.id ? "true" : undefined}>
      <div className="row-head">
        <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: c.id })}>
          {c.title}
        </Link>
        {isDemo(c.externalKeys) ? <span className="demo-tag">demo</span> : null}
        <span className={`state ${stateOf(c).replaceAll(" ", "-")}`}>{stateOf(c)}</span>
        <Archived record={c} />
      </div>
      <dl className="facts compact">
        <dt>Toward</dt>
        <dd>
          {row.target ? (
            <>
              <RecordLink id={row.target.id} /> <span className="muted">{kindOf(row.target)}</span>
            </>
          ) : (
            <RecordLink id={v.targetId} />
          )}
        </dd>
        <dt>Scope</dt>
        <dd>{v.scope}</dd>
        <dt>Decided by</dt>
        <dd>{v.decisionMaker?.name ? actorText(v.decisionMaker) : <span className="muted">not yet: it is not active</span>}</dd>
        <dt>Authority</dt>
        <dd>
          {basis ? (
            <>
              {enumName(AuthorityKind, basis.kind)}: {basis.explanation}
              {basis.decisionIds.map((d) => (
                <span key={d}>
                  {" "}
                  · <DecisionName id={d} />
                </span>
              ))}
              {basis.referenceIds.map((r) => (
                <span key={r} className="muted">
                  {" "}
                  · <SourceLabel id={r} locator="" />
                </span>
              ))}
            </>
          ) : (
            <span className="muted">none yet</span>
          )}
        </dd>
        <dt>{v.period?.start || v.period?.end ? "Period" : "Review"}</dt>
        <dd>{v.period?.start || v.period?.end ? periodText(v.period) : v.reviewCondition || <span className="muted">no period or review condition</span>}</dd>
        <dt>Allocations</dt>
        <dd>
          {row.allocations.length === 0 ? (
            <span className="muted">none declared</span>
          ) : (
            <ul className="plain-list">
              {row.allocations.map((e, i) =>
                e.allocation ? (
                  <li key={e.allocation.id || i}>
                    {e.allocation.resource}: <Amount amount={e.allocation.amount} unit={e.allocation.unit} /> ({enumName(AllocationIntent, e.allocation.intent)}),{" "}
                    {periodText(e.effectivePeriod)}
                    {e.allocation.period?.start || e.allocation.period?.end ? <span className="muted"> · its own period</span> : null}
                  </li>
                ) : null,
              )}
            </ul>
          )}
        </dd>
      </dl>
      <UsageEvidence commitment={c} />
    </li>
  );
}

/** UsageEvidence shows usage recorded against a commitment: dated, sourced observations, never live accounting, never subtracted. */
function UsageEvidence({ commitment }: { commitment: RecordMessage }) {
  const obs = useQuery(HorizonService.method.listContributions, { recordId: commitment.id, kinds: [ContributionKind.OBSERVATION], pageSize: 20 });
  const all = obs.data?.contributions ?? [];
  if (obs.isError) return <p className="error-text">Recorded usage could not be read: {obs.error.message}</p>;
  if (all.length === 0) return null;
  return (
    <div className="usage">
      <p className="fact-label">Recorded usage: external evidence as recorded, not live accounting, and not subtracted from what is declared.</p>
      <ul className="plain-list">
        {all.map((o) => (
          <li key={o.id}>
            {o.body}{" "}
            <span className="muted">
              · recorded <time dateTime={isoOf(o.meta?.createdAt)}>{when(o.meta?.createdAt)}</time>
            </span>
            {o.provenance?.sources.map((s, i) => (
              <span key={i}>
                {" "}
                · <SourceLabel id={s.referenceId} locator={s.locator} />
                <SourceDate referenceId={s.referenceId} revision={s.referenceRevision} sourceTime={s.sourceTime} />
              </span>
            ))}
          </li>
        ))}
      </ul>
      {obs.data?.nextPageToken ? (
        <p className="truncated">
          The first {all.length} observations recorded are shown; the commitment lists them all.{" "}
          <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: commitment.id })}>
            Open it
          </Link>
        </p>
      ) : null}
    </div>
  );
}

/** DecisionName names a cited decision by its choice and who made it. */
function DecisionName({ id }: { id: string }) {
  const res = useQuery(HorizonService.method.getResource, { selector: { case: "ref", value: { type: ResourceType.DECISION, id } } });
  const r = res.data?.resource?.resource;
  if (r?.case !== "decision") return <span className="muted">{res.isError ? "a decision that is not available" : "…"}</span>;
  return (
    <>
      the decision “{r.value.choice}”{r.value.decisionMaker?.name ? `, by ${actorText(r.value.decisionMaker)}` : ""}
    </>
  );
}
