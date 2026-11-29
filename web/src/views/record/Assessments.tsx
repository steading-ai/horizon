import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";

import {
  ActorKind,
  AssessmentJudgment,
  OutcomeMode,
  ResourceType,
  type Assessment,
  type Criterion,
  type Record as RecordMessage,
} from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { enumName, isoOf, targetText } from "../../lib/format";
import { announce } from "../../shell/announce";
import { SourceLabel } from "./Provenance";
import { useRelations } from "./Relations";
import { ageOf, Attribution, dayOf, SourceDate, useFormToggle } from "./support";

const judgments = [AssessmentJudgment.UNKNOWN, AssessmentJudgment.NOT_MET, AssessmentJudgment.PARTLY_MET, AssessmentJudgment.MET];

/** judgmentText says what a judgment means, so unknown never reads as a score of zero. */
function judgmentText(j: AssessmentJudgment): string {
  return j === AssessmentJudgment.UNKNOWN ? "unknown: the evidence recorded is not enough to judge" : enumName(AssessmentJudgment, j);
}

/** sameCriteria reports whether two revisions' criteria mean the same: the same IDs, descriptions, units, and targets. */
export function sameCriteria(a: Criterion[], b: Criterion[]): boolean {
  const key = (c: Criterion) => `${c.id}\u0000${c.description}\u0000${c.unit}\u0000${targetText(c)}`;
  return a.length === b.length && a.every((c, i) => b[i] !== undefined && key(c) === key(b[i]));
}

/**
 * Assessments lists an outcome's assessments, newest as-of first as the
 * service orders them: each with its as-of date and age, the revision it
 * assessed, its observations by criterion, its judgment, evidence, and
 * attribution. Evidence about a revision whose criteria have since changed
 * is marked historical, never progress against the new ones; no assessment
 * means unknown, not zero; and nothing is computed from linked work
 * (docs/ux.md §4).
 */
export function Assessments({ record }: { record: RecordMessage }) {
  const list = useQuery(HorizonService.method.listAssessments, { outcomeId: record.id, includeSuperseded: true, pageSize: 200 });
  const { open, opener, show, hide } = useFormToggle();
  if (record.payload.case !== "outcome") return null;
  const maintain = record.payload.value.mode === OutcomeMode.MAINTAIN;
  const all = list.data?.assessments ?? [];
  return (
    <section className="detail-section" aria-labelledby="assessments-heading">
      <div className="section-head">
        <h3 id="assessments-heading" tabIndex={-1}>
          Assessments
        </h3>
        {!open ? (
          <button ref={opener} type="button" className="link-button" onClick={show}>
            Record assessment
          </button>
        ) : null}
      </div>
      {maintain ? (
        <p className="field-hint">A standing condition: each assessment records how it stood as of its date. It is pursued, never achieved.</p>
      ) : null}
      {open ? <AssessmentForm record={record} onDone={hide} /> : null}
      {list.data && all.length === 0 ? (
        <p className="muted">No assessment is recorded, so how this stands is unknown. Unknown is not zero, and not a failure.</p>
      ) : null}
      <ul className="plain-list">
        {all.map((a) => (
          <AssessmentItem key={a.id} assessment={a} outcome={record} />
        ))}
      </ul>
      {list.data?.nextPageToken ? <p className="truncated">The 200 most recent assessments are shown.</p> : null}
    </section>
  );
}

function AssessmentItem({ assessment: a, outcome }: { assessment: Assessment; outcome: RecordMessage }) {
  const current = outcome.meta?.revision ?? 0n;
  const older = a.outcomeRevision !== current;
  // The criteria an observation names are those of the revision assessed.
  const then = useQuery(
    HorizonService.method.getResource,
    { selector: { case: "ref", value: { type: ResourceType.RECORD, id: outcome.id } }, revision: a.outcomeRevision },
    { enabled: older },
  );
  const assessed = older ? (then.data?.resource?.resource.case === "record" ? then.data.resource.resource.value : undefined) : outcome;
  const criteriaThen = assessed?.payload.case === "outcome" ? assessed.payload.value.criteria : [];
  const criteriaNow = outcome.payload.case === "outcome" ? outcome.payload.value.criteria : [];
  const changed = older && assessed !== undefined && !sameCriteria(criteriaThen, criteriaNow);
  // Until the assessed revision is read, it is not treated as about the current criteria.
  const unread = older && assessed === undefined;
  const superseded = a.supersededById !== "";
  return (
    <li className={`assessment${changed ? " historical" : ""}${superseded ? " superseded" : ""}`}>
      <p className="row-head">
        <span className={`judgment ${enumName(AssessmentJudgment, a.judgment).replaceAll(" ", "-")}`}>{judgmentText(a.judgment)}</span>
        {superseded ? <span className="state">superseded</span> : null}
        {changed ? <span className="state">historical</span> : null}
      </p>
      <p className="row-fact muted">
        As of <time dateTime={isoOf(a.asOf)}>{dayOf(a.asOf)}</time> ({ageOf(a.asOf)}), assessing revision {String(a.outcomeRevision)}, <Attribution provenance={a.provenance} />
      </p>
      {unread ? (
        <p className="row-fact">
          {then.isError
            ? `Revision ${String(a.outcomeRevision)} could not be read, so whether its criteria differ is unknown; treat this as evidence about revision ${String(a.outcomeRevision)}, not the current one.`
            : `Reading revision ${String(a.outcomeRevision)}, which this assessed…`}
        </p>
      ) : changed ? (
        <p className="row-fact">
          The criteria have changed since revision {String(a.outcomeRevision)}. This is evidence about those criteria, not progress against the current ones.
        </p>
      ) : older && assessed ? (
        <p className="row-fact muted">The outcome has been revised since, with the same criteria.</p>
      ) : null}
      {a.observations.length > 0 ? (
        <ul className="plain-list observations">
          {a.observations.map((o, i) => {
            const c = criteriaThen.find((x) => x.id === o.criterionId);
            return (
              <li key={i}>
                {o.criterionId ? <span className="fact-label">{c ? c.description : `criterion ${o.criterionId}`} — </span> : null}
                {o.decimalValue !== undefined ? <strong>{`${o.decimalValue}${o.unit ? ` ${o.unit}` : ""} `}</strong> : null}
                {c && targetText(c) ? <span className="muted">{`(target ${targetText(c)}) `}</span> : null}
                {o.text}
              </li>
            );
          })}
        </ul>
      ) : (
        <p className="row-fact muted">No observation is recorded.</p>
      )}
      {a.provenance && a.provenance.sources.length > 0 ? (
        <ul className="plain-list sources">
          {a.provenance.sources.map((s, i) => (
            <li key={`${String(i)}:${s.referenceId}`}>
              Evidence: <SourceLabel id={s.referenceId} locator={s.locator} />
              <SourceDate referenceId={s.referenceId} revision={s.referenceRevision} sourceTime={s.sourceTime} />
            </li>
          ))}
        </ul>
      ) : (
        <p className="row-fact muted">No evidence is cited.</p>
      )}
    </li>
  );
}

interface ObservationDraft {
  criterionId: string;
  text: string;
  value: string;
  unit: string;
}

function today(): string {
  const d = new Date();
  return `${String(d.getFullYear())}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

/** AssessmentForm records an assessment of the outcome's current revision: one observation per criterion, any general ones, a judgment, evidence, and attribution. */
function AssessmentForm({ record, onDone }: { record: RecordMessage; onDone: () => void }) {
  const id = useId();
  const queryClient = useQueryClient();
  const save = useMutation(HorizonService.method.recordAssessment);
  const relations = useRelations(record.id);
  // The form assesses the revision it opened on: its criteria are the rows,
  // and that revision is sent, so the outcome changing meanwhile cannot
  // attach an observation to a criterion whose meaning moved.
  const [revision] = useState(() => record.meta?.revision ?? 0n);
  const [criteria] = useState(() => (record.payload.case === "outcome" ? record.payload.value.criteria : []));
  const [asOf, setAsOf] = useState(today);
  const [judgment, setJudgment] = useState<AssessmentJudgment>(AssessmentJudgment.UNKNOWN);
  const [rows, setRows] = useState<ObservationDraft[]>(() => criteria.map((c) => ({ criterionId: c.id, text: "", value: "", unit: c.unit })));
  const [evidence, setEvidence] = useState<string[]>([]);
  const [author, setAuthor] = useState("");
  const [authorKind, setAuthorKind] = useState<ActorKind>(ActorKind.PERSON);
  const [failure, setFailure] = useState<Failure | null>(null);
  const references = (relations.data?.relations ?? []).filter((r) => !r.removed && r.source?.type === ResourceType.REFERENCE).map((r) => r.source?.id ?? "");
  const setRow = (i: number, patch: Partial<ObservationDraft>) => {
    setRows(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  };

  const submit = async () => {
    setFailure(null);
    const observations = rows
      .filter((r) => r.text.trim() || r.value.trim())
      .map((r) => ({ criterionId: r.criterionId, text: r.text.trim(), ...(r.value.trim() ? { decimalValue: r.value.trim(), unit: r.unit.trim() } : {}) }));
    try {
      await save.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: {
          outcomeId: record.id,
          assessment: {
            outcomeRevision: revision,
            asOf: timestampFromDate(new Date(`${asOf}T00:00:00`)),
            judgment,
            observations,
            provenance: {
              ...(author.trim() ? { attributedTo: { name: author.trim(), kind: authorKind } } : {}),
              sources: [...new Set(evidence)].map((referenceId) => ({ referenceId })),
            },
          },
        },
      });
      announce("Assessment recorded. Earlier ones stay as they were.");
      await queryClient.invalidateQueries();
      onDone();
    } catch (err) {
      setFailure(failureOf(err));
    }
  };

  return (
    <form
      className="support-form"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <p className="field-hint">
        It assesses revision {String(revision)} of this outcome
        {record.meta?.revision !== revision ? `, as it stood when this form opened; it is now at revision ${String(record.meta?.revision ?? 0n)}` : ""}. Leave any criterion without an observation if nothing was observed.</p>
      <div className="field">
        <label htmlFor={`${id}-asof`}>As of (required)</label>
        <input
          id={`${id}-asof`}
          className="input"
          type="date"
          required
          // The form opened to be filled in.
          autoFocus
          value={asOf}
          onChange={(e) => {
            setAsOf(e.target.value);
          }}
        />
      </div>
      <div className="field">
        <label htmlFor={`${id}-judgment`}>Judgment</label>
        <select
          id={`${id}-judgment`}
          className="input"
          value={String(judgment)}
          onChange={(e) => {
            const j = judgments.find((x) => String(x) === e.target.value);
            if (j !== undefined) setJudgment(j);
          }}
        >
          {judgments.map((j) => (
            <option key={j} value={String(j)}>
              {j === AssessmentJudgment.UNKNOWN ? "unknown (not enough evidence)" : enumName(AssessmentJudgment, j)}
            </option>
          ))}
        </select>
      </div>
      <fieldset className="list-field">
        <legend>Observations</legend>
        {rows.map((r, i) => {
          const c = criteria.find((x) => x.id === r.criterionId);
          const name = c ? c.description : "A general observation";
          return (
            <div key={i} className="observation-row">
              <p className="fact-label">
                {name}
                {c && targetText(c) ? ` (target ${targetText(c)})` : ""}
              </p>
              <label className="visually-hidden" htmlFor={`${id}-obs-${String(i)}`}>
                What was observed: {name}
              </label>
              <input
                id={`${id}-obs-${String(i)}`}
                className="input"
                placeholder="What was observed"
                value={r.text}
                onChange={(e) => {
                  setRow(i, { text: e.target.value });
                }}
              />
              <label className="visually-hidden" htmlFor={`${id}-val-${String(i)}`}>
                Measured value: {name}
              </label>
              <input
                id={`${id}-val-${String(i)}`}
                className="input value"
                inputMode="decimal"
                placeholder="Value, if measured"
                value={r.value}
                onChange={(e) => {
                  setRow(i, { value: e.target.value });
                }}
              />
              <label className="visually-hidden" htmlFor={`${id}-unit-${String(i)}`}>
                Unit: {name}
              </label>
              <input
                id={`${id}-unit-${String(i)}`}
                className="input unit"
                placeholder="Unit"
                value={r.unit}
                onChange={(e) => {
                  setRow(i, { unit: e.target.value });
                }}
              />
            </div>
          );
        })}
        <button
          type="button"
          className="link-button"
          onClick={() => {
            setRows([...rows, { criterionId: "", text: "", value: "", unit: "" }]);
          }}
        >
          Add a general observation
        </button>
      </fieldset>
      <fieldset className="list-field">
        <legend>Evidence</legend>
        {references.length === 0 ? <p className="muted">No reference is attached to this outcome yet; attach one under References to cite it here.</p> : null}
        {references.map((ref) => (
          <label key={ref} className="toggle">
            <input
              type="checkbox"
              checked={evidence.includes(ref)}
              onChange={(e) => {
                setEvidence(e.target.checked ? [...evidence, ref] : evidence.filter((x) => x !== ref));
              }}
            />
            <SourceLabel id={ref} locator="" />
          </label>
        ))}
      </fieldset>
      <div className="field">
        <label htmlFor={`${id}-author`}>Assessed by (left empty, it is not stated)</label>
        <input
          id={`${id}-author`}
          className="input"
          value={author}
          onChange={(e) => {
            setAuthor(e.target.value);
          }}
        />
        <select
          aria-label="Who that is"
          className="input"
          value={String(authorKind)}
          disabled={!author.trim()}
          onChange={(e) => {
            const k = [ActorKind.PERSON, ActorKind.AGENT, ActorKind.UNKNOWN].find((x) => String(x) === e.target.value);
            if (k !== undefined) setAuthorKind(k);
          }}
        >
          <option value={String(ActorKind.PERSON)}>a person</option>
          <option value={String(ActorKind.AGENT)}>an agent</option>
          <option value={String(ActorKind.UNKNOWN)}>not known</option>
        </select>
      </div>
      {failure ? (
        <p className="error-text" role="alert">
          Not recorded: {failure.message}
        </p>
      ) : null}
      <div className="actions">
        <button type="submit" className="button primary" disabled={save.isPending}>
          Record assessment
        </button>
        <button type="button" className="link-button" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}
