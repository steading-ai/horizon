import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Link } from "@tanstack/react-router";

import { ComparisonOperator, OutcomeMode, OutcomeScale, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { enumName } from "../../lib/format";
import { RecordTitle } from "./useRecord";

const operatorWords: Partial<Record<ComparisonOperator, string>> = {
  [ComparisonOperator.LT]: "less than",
  [ComparisonOperator.LTE]: "at most",
  [ComparisonOperator.EQ]: "exactly",
  [ComparisonOperator.GTE]: "at least",
  [ComparisonOperator.GT]: "more than",
};

/** ViewFields shows a record's typed fields, as its kind defines them. */
export function ViewFields({ record }: { record: RecordMessage }) {
  const p = record.payload;
  const rows: [string, React.ReactNode][] = [];
  switch (p.case) {
    case "interest":
      if (p.value.focus) rows.push(["Focus", p.value.focus]);
      break;
    case "inquiry":
      rows.push(["Question", p.value.question]);
      if (p.value.openQuestions.length > 0) {
        rows.push([
          "Open questions",
          <ul className="plain-list" key="q">
            {p.value.openQuestions.map((q) => (
              <li key={q.id}>
                {q.question}
                {q.resolved ? <span className="muted"> (resolved)</span> : null}
              </li>
            ))}
          </ul>,
        ]);
      }
      break;
    case "outcome":
      rows.push(["Desired condition", p.value.desiredCondition]);
      rows.push(["Mode", enumName(OutcomeMode, p.value.mode)]);
      if (p.value.scale !== OutcomeScale.UNSPECIFIED) rows.push(["Scale", enumName(OutcomeScale, p.value.scale)]);
      if (p.value.targetDate) rows.push(["Target date", <time key="d" dateTime={p.value.targetDate}>{p.value.targetDate}</time>]);
      if (p.value.reviewCondition) rows.push(["Review condition", p.value.reviewCondition]);
      if (p.value.criteria.length > 0) {
        rows.push([
          "Criteria",
          <ul className="plain-list" key="c">
            {p.value.criteria.map((c) => (
              <li key={c.id}>
                {c.description}
                {c.target ? (
                  <span className="muted num">
                    {" "}
                    ({operatorWords[c.target.operator]} {c.target.decimalValue}
                    {c.unit ? ` ${c.unit}` : ""})
                  </span>
                ) : null}
              </li>
            ))}
          </ul>,
        ]);
      }
      break;
    case "strategy":
      rows.push(["Approach", p.value.approach]);
      if (p.value.assumptions.length > 0) {
        rows.push(["Assumptions", <ul className="plain-list" key="a">{p.value.assumptions.map((a) => <li key={a.id}>{a.statement}</li>)}</ul>]);
      }
      if (p.value.reviewConditions.length > 0) {
        rows.push(["Review conditions", <ul className="plain-list" key="r">{p.value.reviewConditions.map((c, i) => <li key={i}>{c}</li>)}</ul>]);
      }
      break;
    case "possibility":
      if (p.value.adoptionTargetIds.length > 0) {
        rows.push([
          "Became",
          <ul className="plain-list" key="b">
            {p.value.adoptionTargetIds.map((id) => (
              <li key={id}>
                <RecordLink id={id} />
              </li>
            ))}
          </ul>,
        ]);
      }
      break;
    case "commitment":
      rows.push(["Target", <RecordLink key="t" id={p.value.targetId} />]);
      rows.push(["Scope", p.value.scope]);
      if (p.value.owner?.name) rows.push(["Owner", p.value.owner.name]);
      if (p.value.decisionMaker?.name) rows.push(["Decided by", p.value.decisionMaker.name]);
      if (p.value.authorityBasis?.explanation) rows.push(["Authority", p.value.authorityBasis.explanation]);
      if (p.value.period?.start || p.value.period?.end) {
        const d = (t: typeof p.value.period.start) => (t ? timestampDate(t).toISOString().slice(0, 10) : "open");
        rows.push(["Period", `${d(p.value.period.start)} to ${d(p.value.period.end)}`]);
      }
      if (p.value.reviewCondition) rows.push(["Review condition", p.value.reviewCondition]);
      if (p.value.allocations.length > 0) {
        rows.push([
          "Declared",
          <ul className="plain-list" key="al">
            {p.value.allocations.map((a) => (
              <li key={a.id} className="num">
                {a.amount ? `${a.amount} ${a.unit} of ` : `${a.unit} of `}
                {a.resource}
              </li>
            ))}
          </ul>,
        ]);
      }
      break;
    default:
      break;
  }
  if (rows.length === 0) return null;
  return (
    <dl className="facts">
      {rows.map(([k, v]) => (
        <div className="fact" key={k}>
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

/** RecordLink names a record by its title and opens it in the panel. */
function RecordLink({ id }: { id: string }) {
  return (
    <Link to="." search={(prev) => ({ ...prev, record: id })}>
      <RecordTitle id={id} />
    </Link>
  );
}
