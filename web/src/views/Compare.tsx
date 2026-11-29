import { Link, useSearch } from "@tanstack/react-router";

import { Loading } from "../components/RecordTable";
import type { Record as RecordMessage } from "../gen/horizon/v1/resources_pb";
import { stateOf } from "../lib/format";
import { useAreas } from "../shell/areas";
import { useAdvancing } from "./record/OutcomeStrategies";
import { RecordTitle } from "./record/useRecord";

export interface CompareSearch {
  /** outcome is the outcome whose advancing strategies are compared. */
  outcome?: string;
}

const ulid = /^[0-9A-HJKMNP-TV-Z]{26}$/;

/** compareSearchOf keeps a well-formed outcome ID. */
export function compareSearchOf(raw: Record<string, unknown>): CompareSearch {
  return typeof raw.outcome === "string" && ulid.test(raw.outcome) ? { outcome: raw.outcome } : {};
}

/**
 * Compare places the stored approaches, assumptions, and review conditions
 * of the strategies advancing an outcome side by side, in order by title.
 * It ranks nothing, scores nothing, and recommends nothing (docs/ux.md §4).
 */
export function Compare() {
  const { outcome } = compareSearchOf(useSearch({ strict: false }));
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Compare strategies
        </h1>
        <p>
          {outcome ? (
            <>
              The strategies advancing <RecordTitle id={outcome} />, side by side as they are stored, in order by title. This is no recommendation.
            </>
          ) : (
            "Open an outcome and choose to compare the strategies advancing it."
          )}
        </p>
      </div>
      {outcome ? <Table outcome={outcome} /> : null}
    </section>
  );
}

function Table({ outcome }: { outcome: string }) {
  const { strategies, error } = useAdvancing(outcome);
  const areas = useAreas();
  if (error) return <p className="error-text">The strategies could not be read: {error.message}</p>;
  if (!strategies) return <Loading />;
  if (strategies.length === 0) return <p className="muted">No strategy advances this outcome.</p>;
  const row = (label: string, cell: (s: RecordMessage) => React.ReactNode) => (
    <tr>
      <th scope="row">{label}</th>
      {strategies.map((s) => (
        <td key={s.id} data-label={s.title}>
          {cell(s)}
        </td>
      ))}
    </tr>
  );
  const list = (items: string[]) =>
    items.length === 0 ? (
      <span className="muted">none stated</span>
    ) : (
      <ul className="plain-list">
        {items.map((t, i) => (
          <li key={i}>{t}</li>
        ))}
      </ul>
    );
  return (
    <>
      {/* On a narrow screen the table's head, which links each strategy, is set aside: they are linked here instead. */}
      <ul className="plain-list link-list narrow-only" aria-label="The strategies compared">
        {strategies.map((s) => (
          <li key={s.id}>
            <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: s.id })}>
              {s.title}
            </Link>
          </li>
        ))}
      </ul>
      {/* A table wider than the view scrolls; the region takes focus so a keyboard can scroll it. */}
      <div className="compare-scroll" role="region" aria-label="Strategies side by side" tabIndex={0}>
        <table className="rows strategy-compare">
          <caption className="visually-hidden">Strategies advancing the outcome, side by side</caption>
          <thead>
            <tr>
              <th scope="col">
                <span className="visually-hidden">Field</span>
              </th>
              {strategies.map((s) => (
                <th key={s.id} scope="col">
                  <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: s.id })}>
                    {s.title}
                  </Link>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {row("State", (s) => <span className={`state ${stateOf(s).replaceAll(" ", "-")}`}>{stateOf(s)}</span>)}
            {row("Approach", (s) => (s.payload.case === "strategy" ? s.payload.value.approach : ""))}
            {row("Assumptions", (s) => list(s.payload.case === "strategy" ? s.payload.value.assumptions.map((a) => a.statement) : []))}
            {row("Review conditions", (s) => list(s.payload.case === "strategy" ? s.payload.value.reviewConditions : []))}
            {row("Areas", (s) =>
              s.areaIds.length === 0 ? <span className="muted">none</span> : s.areaIds.map((id) => areas.entries?.find((e) => e.area?.id === id)?.area?.name ?? "an archived area").join(" · "),
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}
