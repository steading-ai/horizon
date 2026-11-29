import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Link } from "@tanstack/react-router";

import { AllocationIntent, AssessmentJudgment, type Assessment, type Decision, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { enumName, isDemo, isoOf, kindOf, stateOf, targetText, when } from "../../lib/format";
import type { Direction } from "../../lib/direction";
import { useAreas } from "../../shell/areas";
import { useShellSearch } from "../../shell/search";
import { RecordLink } from "../record/useRecord";

/** day is a timestamp as a calendar date, which is all an as-of or decision date needs. */
const dayFormat = new Intl.DateTimeFormat(undefined, { year: "numeric", month: "short", day: "numeric" });
export function day(ts: Parameters<typeof timestampDate>[0] | undefined): string {
  return ts ? dayFormat.format(timestampDate(ts)) : "";
}

/** summaryOf is the line that says what a record is for: its desired condition, approach, scope, or question. */
function summaryOf(r: RecordMessage): string {
  switch (r.payload.case) {
    case "outcome":
      return r.payload.value.desiredCondition;
    case "strategy":
      return r.payload.value.approach;
    case "commitment":
      return r.payload.value.scope;
    case "inquiry":
      return r.payload.value.question;
    case "interest":
      return r.payload.value.focus ?? "";
    default:
      return r.body;
  }
}

/**
 * Archived flags an archived record. Archiving only hides, so a commitment
 * still counts as an investment, and says so (docs/ux.md §4, Portfolio).
 */
export function Archived({ record }: { record: RecordMessage }) {
  if (!record.archived) return null;
  return <span className="state">{record.payload.case === "commitment" ? "archived, still counted" : "archived"}</span>;
}

/** AreaNames names the areas a record belongs to, for a row in the global scope. */
function AreaNames({ ids }: { ids: string[] }) {
  const areas = useAreas();
  if (ids.length === 0) return <span className="row-areas muted">No area</span>;
  const names = ids.map((id) => areas.entries?.find((e) => e.area?.id === id)?.area?.name ?? "an archived area");
  return (
    <span className="row-areas">
      <span className="visually-hidden">Areas: </span>
      {names.join(" · ")}
    </span>
  );
}

/** Row is one record in an overview list: its title opens it beside the list. */
function Row({ record, children, showKind = false }: { record: RecordMessage; children?: React.ReactNode; showKind?: boolean }) {
  const search = useShellSearch();
  const state = stateOf(record);
  const summary = summaryOf(record);
  return (
    <li className={search.record === record.id ? "direction-row selected" : "direction-row"} aria-current={search.record === record.id ? "true" : undefined}>
      <div className="row-head">
        <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: record.id })}>
          {record.title}
        </Link>
        {isDemo(record.externalKeys) ? <span className="demo-tag">demo</span> : null}
        {showKind ? <span className="row-kind">{kindOf(record)}</span> : null}
        <span className={`state ${state.replaceAll(" ", "-")}`}>{state}</span>
        <Archived record={record} />
        {!search.area && !search.unassigned ? <AreaNames ids={record.areaIds} /> : null}
      </div>
      {summary ? <p className="row-summary">{summary}</p> : null}
      {children}
    </li>
  );
}

/** Named links a record by the title the direction already holds, reading it only when the direction does not. */
function Named({ direction, id }: { direction: Direction; id: string }) {
  const known = direction.record(id);
  if (!known) return <RecordLink id={id} />;
  return (
    <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: id })}>
      {known.title}
    </Link>
  );
}

/** LatestAssessment says what the latest assessment found, against the criterion it observed. */
function LatestAssessment({ outcome, assessment }: { outcome: RecordMessage; assessment: Assessment | undefined }) {
  if (!assessment) return <p className="row-fact muted">No assessment yet.</p>;
  const criteria = outcome.payload.case === "outcome" ? outcome.payload.value.criteria : [];
  const observed = assessment.observations.map((o) => {
    const c = criteria.find((x) => x.id === o.criterionId);
    const value = o.decimalValue !== undefined ? `${o.decimalValue}${o.unit ? ` ${o.unit}` : ""} observed` : "";
    const target = c ? targetText(c) : "";
    return [value, target ? `target ${target}` : "", o.text].filter(Boolean).join("; ");
  });
  return (
    <p className="row-fact">
      <span className="fact-label">Latest assessment:</span>{" "}
      <span className={`judgment ${enumName(AssessmentJudgment, assessment.judgment).replaceAll(" ", "-")}`}>
        {enumName(AssessmentJudgment, assessment.judgment)}
      </span>
      , as of <time dateTime={isoOf(assessment.asOf)}>{day(assessment.asOf)}</time>
      {assessment.outcomeRevision !== outcome.meta?.revision
        ? `, about revision ${String(assessment.outcomeRevision)}; the outcome has changed since, so it may concern earlier criteria`
        : ""}
      {observed.length > 0 ? `. ${observed.join(". ")}` : ""}
    </p>
  );
}

/** Allocation says which commitments go toward an outcome, or plainly that none does. */
function Allocation({ direction, outcome }: { direction: Direction; outcome: RecordMessage }) {
  const allocated = direction.allocations(outcome.id);
  if (allocated.length === 0) {
    return (
      <p className="row-fact unallocated">
        <span className="fact-label">Unallocated:</span> no active or paused commitment is aimed at it, or at a strategy or outcome that advances it.
      </p>
    );
  }
  return (
    <p className="row-fact">
      <span className="fact-label">Committed:</span>{" "}
      {allocated.map((a, i) => (
        <span key={a.commitment.id}>
          {i > 0 ? "; " : ""}
          <Named direction={direction} id={a.commitment.id} />
          {stateOf(a.commitment) === "paused" ? " (paused)" : ""}
          {a.via ? (
            <>
              {" "}
              through <Named direction={direction} id={a.via} />
            </>
          ) : null}
        </span>
      ))}
    </p>
  );
}

/** OutcomeRow is an outcome with its latest assessment and what is committed toward it. */
export function OutcomeRow({ direction, record }: { direction: Direction; record: RecordMessage }) {
  return (
    <Row record={record}>
      <LatestAssessment outcome={record} assessment={direction.assessment(record.id)} />
      <Allocation direction={direction} outcome={record} />
    </Row>
  );
}

/** StrategyRow is a strategy with the outcomes it advances. */
export function StrategyRow({ direction, record }: { direction: Direction; record: RecordMessage }) {
  const toward = direction.advances(record.id);
  return (
    <Row record={record}>
      {toward.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Advances:</span>{" "}
          {toward.map((id, i) => (
            <span key={id}>
              {i > 0 ? "; " : ""}
              <Named direction={direction} id={id} />
            </span>
          ))}
        </p>
      ) : null}
    </Row>
  );
}

/** CommitmentRow is a commitment with its target and its declared allocations, never summed. */
export function CommitmentRow({ direction, record }: { direction: Direction; record: RecordMessage }) {
  if (record.payload.case !== "commitment") return null;
  const c = record.payload.value;
  return (
    <Row record={record}>
      <p className="row-fact">
        <span className="fact-label">Toward:</span> <Named direction={direction} id={c.targetId} />
      </p>
      {c.allocations.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Declared:</span>{" "}
          {c.allocations
            .map((a) => `${a.resource}: ${a.amount === undefined ? "no amount stated" : `${a.amount} ${a.unit}`}${a.intent === AllocationIntent.UNSPECIFIED ? "" : ` (${enumName(AllocationIntent, a.intent)})`}`)
            .join("; ")}
        </p>
      ) : null}
    </Row>
  );
}

/** ExplorationRow is an inquiry or possibility: something to consider, not an item to finish. */
export function ExplorationRow({ record }: { record: RecordMessage }) {
  return <Row record={record} showKind />;
}

/** DecisionRow is a recorded decision, with when it was made and what it concerns. */
export function DecisionRow({ direction, decision }: { direction: Direction; decision: Decision }) {
  const at = decision.decidedAt ?? decision.meta?.createdAt;
  return (
    <li className="direction-row">
      <p className="row-head decision-choice">{decision.choice}</p>
      <p className="row-fact muted">
        {decision.decidedAt ? "Decided" : "Recorded"} <time dateTime={isoOf(at)}>{when(at)}</time>
        {decision.decisionMaker?.name ? ` by ${decision.decisionMaker.name}` : ""}
        {decision.affectedRecordIds.length > 0 ? (
          <>
            {". Concerns "}
            {decision.affectedRecordIds.map((id, i) => (
              <span key={id}>
                {i > 0 ? "; " : ""}
                <Named direction={direction} id={id} />
              </span>
            ))}
          </>
        ) : null}
      </p>
    </li>
  );
}
