import { useQuery } from "@connectrpc/connect-query";

import { RecordKind } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { ActorKind, ComparisonOperator, OutcomeMode, OutcomeScale, type Draft } from "./model";
import { ListEditor, Select, TextArea, TextField } from "./fields";

/** Errors maps a field, as an update mask names it, to the server's word on it. */
export type Errors = Partial<Record<string, string>>;

const operators: { value: ComparisonOperator; label: string }[] = [
  { value: ComparisonOperator.UNSPECIFIED, label: "No numeric target" },
  { value: ComparisonOperator.LT, label: "less than" },
  { value: ComparisonOperator.LTE, label: "at most" },
  { value: ComparisonOperator.EQ, label: "exactly" },
  { value: ComparisonOperator.GTE, label: "at least" },
  { value: ComparisonOperator.GT, label: "more than" },
];

/** newId marks a new list row; the server assigns its real ID. */
const newId = () => "";

/**
 * Editor edits a record's draft: the common fields, then the kind's own
 * typed fields (docs/domain-model.md §4). It holds no state of its own, so
 * a conflict or a refusal never loses what was typed.
 */
export function Editor({ draft, onChange, errors }: { draft: Draft; onChange: (d: Draft) => void; errors: Errors }) {
  const set = (patch: Partial<Draft>) => {
    onChange({ ...draft, ...patch });
  };
  return (
    <div className="editor">
      <TextField
        label="Title"
        required
        value={draft.title}
        error={errors.title}
        onChange={(title) => {
          set({ title });
        }}
      />
      {draft.interest ? (
        <TextField
          label="Focus"
          hint="What about it holds your attention."
          value={draft.interest.focus}
          error={errors["interest.focus"]}
          onChange={(focus) => {
            set({ interest: { focus } });
          }}
        />
      ) : null}
      {draft.inquiry ? <InquiryFields draft={draft} set={set} errors={errors} /> : null}
      {draft.outcome ? <OutcomeFields draft={draft} set={set} errors={errors} /> : null}
      {draft.strategy ? <StrategyFields draft={draft} set={set} errors={errors} /> : null}
      {draft.commitment ? <CommitmentFields draft={draft} set={set} errors={errors} /> : null}
      <TextArea
        label="Body"
        hint="The current account, in Markdown."
        rows={6}
        value={draft.body}
        error={errors.body}
        onChange={(body) => {
          set({ body });
        }}
      />
      <TextField
        label="Tags"
        hint="Separated by commas."
        value={draft.tags}
        error={errors.tags}
        onChange={(tags) => {
          set({ tags });
        }}
      />
    </div>
  );
}

interface KindProps {
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
  errors: Errors;
}

function InquiryFields({ draft, set, errors }: KindProps) {
  const q = draft.inquiry;
  if (!q) return null;
  return (
    <>
      <TextArea
        label="Question"
        required
        value={q.question}
        error={errors["inquiry.question"]}
        onChange={(question) => {
          set({ inquiry: { ...q, question } });
        }}
      />
      <ListEditor
        label="Open questions"
        rowError={(i) => errors[`inquiry.open_questions[${i}]`]}
        addLabel="Add an open question"
        items={q.openQuestions}
        error={errors["inquiry.open_questions"]}
        empty={() => ({ id: newId(), question: "", resolved: false })}
        onChange={(openQuestions) => {
          set({ inquiry: { ...q, openQuestions } });
        }}
        row={(item, update, i, invalid) => (
          <>
            <input
              className="input grow"
              aria-invalid={invalid || undefined}
              aria-label={`Open question ${i + 1}`}
              value={item.question}
              onChange={(e) => {
                update({ ...item, question: e.target.value });
              }}
            />
            <label className="toggle">
              <input
                type="checkbox"
                checked={item.resolved}
                onChange={(e) => {
                  update({ ...item, resolved: e.target.checked });
                }}
              />
              resolved
            </label>
          </>
        )}
      />
    </>
  );
}

function OutcomeFields({ draft, set, errors }: KindProps) {
  const o = draft.outcome;
  if (!o) return null;
  return (
    <>
      <TextArea
        label="Desired condition"
        required
        value={o.desiredCondition}
        error={errors["outcome.desired_condition"]}
        onChange={(desiredCondition) => {
          set({ outcome: { ...o, desiredCondition } });
        }}
      />
      <div className="field-row">
        <Select
          label="Mode"
          value={o.mode}
          error={errors["outcome.mode"]}
          hint="Achieve a condition, or maintain one."
          options={[
            { value: OutcomeMode.ACHIEVE, label: "achieve" },
            { value: OutcomeMode.MAINTAIN, label: "maintain" },
          ]}
          onChange={(mode) => {
            set({ outcome: { ...o, mode } });
          }}
        />
        <Select
          label="Scale"
          value={o.scale}
          error={errors["outcome.scale"]}
          options={[
            { value: OutcomeScale.UNSPECIFIED, label: "none" },
            { value: OutcomeScale.AMBITION, label: "ambition" },
            { value: OutcomeScale.GOAL, label: "goal" },
            { value: OutcomeScale.OBJECTIVE, label: "objective" },
          ]}
          onChange={(scale) => {
            set({ outcome: { ...o, scale } });
          }}
        />
        <TextField
          label="Target date"
          type="date"
          value={o.targetDate}
          error={errors["outcome.target_date"]}
          onChange={(targetDate) => {
            set({ outcome: { ...o, targetDate } });
          }}
        />
      </div>
      <TextField
        label="Review condition"
        hint="When it should be reconsidered."
        value={o.reviewCondition}
        error={errors["outcome.review_condition"]}
        onChange={(reviewCondition) => {
          set({ outcome: { ...o, reviewCondition } });
        }}
      />
      <ListEditor
        label="Criteria"
        rowError={(i) => errors[`outcome.criteria[${i}]`]}
        addLabel="Add a criterion"
        items={o.criteria}
        error={errors["outcome.criteria"]}
        empty={() => ({ id: newId(), description: "", unit: "", operator: ComparisonOperator.UNSPECIFIED, value: "" })}
        onChange={(criteria) => {
          set({ outcome: { ...o, criteria } });
        }}
        row={(c, update, i, invalid) => (
          <>
            <input
              className="input grow"
              aria-invalid={invalid || undefined}
              aria-label={`Criterion ${i + 1}`}
              value={c.description}
              onChange={(e) => {
                update({ ...c, description: e.target.value });
              }}
            />
            <select
              className="input"
              aria-label={`Criterion ${i + 1} target`}
              value={String(c.operator)}
              onChange={(e) => {
                update({ ...c, operator: operators.find((op) => String(op.value) === e.target.value)?.value ?? ComparisonOperator.UNSPECIFIED });
              }}
            >
              {operators.map((op) => (
                <option key={op.value} value={String(op.value)}>
                  {op.label}
                </option>
              ))}
            </select>
            {c.operator !== ComparisonOperator.UNSPECIFIED ? (
              <>
                <input
                  className="input num narrow"
                  aria-label={`Criterion ${i + 1} value`}
                  inputMode="decimal"
                  value={c.value}
                  onChange={(e) => {
                    update({ ...c, value: e.target.value });
                  }}
                />
                <input
                  className="input narrow"
                  aria-label={`Criterion ${i + 1} unit`}
                  placeholder="unit"
                  value={c.unit}
                  onChange={(e) => {
                    update({ ...c, unit: e.target.value });
                  }}
                />
              </>
            ) : null}
          </>
        )}
      />
    </>
  );
}

function StrategyFields({ draft, set, errors }: KindProps) {
  const s = draft.strategy;
  if (!s) return null;
  return (
    <>
      <TextArea
        label="Approach"
        required
        value={s.approach}
        error={errors["strategy.approach"]}
        onChange={(approach) => {
          set({ strategy: { ...s, approach } });
        }}
      />
      <ListEditor
        label="Assumptions"
        rowError={(i) => errors[`strategy.assumptions[${i}]`]}
        addLabel="Add an assumption"
        items={s.assumptions}
        error={errors["strategy.assumptions"]}
        empty={() => ({ id: newId(), statement: "" })}
        onChange={(assumptions) => {
          set({ strategy: { ...s, assumptions } });
        }}
        row={(a, update, i, invalid) => (
          <input
            className="input grow"
            aria-invalid={invalid || undefined}
            aria-label={`Assumption ${i + 1}`}
            value={a.statement}
            onChange={(e) => {
              update({ ...a, statement: e.target.value });
            }}
          />
        )}
      />
      <ListEditor
        label="Review conditions"
        rowError={(i) => errors[`strategy.review_conditions[${i}]`]}
        addLabel="Add a review condition"
        items={s.reviewConditions}
        error={errors["strategy.review_conditions"]}
        empty={() => ""}
        onChange={(reviewConditions) => {
          set({ strategy: { ...s, reviewConditions } });
        }}
        row={(c, update, i, invalid) => (
          <input
            className="input grow"
            aria-invalid={invalid || undefined}
            aria-label={`Review condition ${i + 1}`}
            value={c}
            onChange={(e) => {
              update(e.target.value);
            }}
          />
        )}
      />
    </>
  );
}

function CommitmentFields({ draft, set, errors }: KindProps) {
  const c = draft.commitment;
  const targets = useQuery(HorizonService.method.listRecords, {
    kinds: [RecordKind.OUTCOME, RecordKind.STRATEGY, RecordKind.INQUIRY, RecordKind.POSSIBILITY, RecordKind.INTEREST],
    pageSize: 200,
  });
  if (!c) return null;
  const options = [
    ...(targets.data?.records.some((r) => r.id === c.targetId) || c.targetId === "" ? [] : [{ value: c.targetId, label: c.targetId }]),
    ...(targets.data?.records.map((r) => ({ value: r.id, label: r.title })) ?? []),
  ];
  return (
    <>
      <Select
        label="Target"
        value={c.targetId}
        error={errors["commitment.target_id"]}
        hint="What the investment is for."
        options={options}
        onChange={(targetId) => {
          set({ commitment: { ...c, targetId } });
        }}
      />
      <TextArea
        label="Scope"
        required
        value={c.scope}
        error={errors["commitment.scope"]}
        onChange={(scope) => {
          set({ commitment: { ...c, scope } });
        }}
      />
      <div className="field-row">
        <TextField
          label="Owner"
          value={c.ownerName}
          error={errors["commitment.owner"]}
          onChange={(ownerName) => {
            set({ commitment: { ...c, ownerName } });
          }}
        />
        <Select
          label="Owner is"
          value={c.ownerKind}
          options={[
            { value: ActorKind.PERSON, label: "a person" },
            { value: ActorKind.AGENT, label: "an agent" },
            { value: ActorKind.UNKNOWN, label: "not known" },
          ]}
          onChange={(ownerKind) => {
            set({ commitment: { ...c, ownerKind } });
          }}
        />
      </div>
      <div className="field-row">
        <TextField
          label="From"
          type="date"
          value={c.periodStart}
          error={errors["commitment.period"]}
          onChange={(periodStart) => {
            set({ commitment: { ...c, periodStart } });
          }}
        />
        <TextField
          label="Until"
          type="date"
          value={c.periodEnd}
          onChange={(periodEnd) => {
            set({ commitment: { ...c, periodEnd } });
          }}
        />
      </div>
      <TextField
        label="Review condition"
        value={c.reviewCondition}
        error={errors["commitment.review_condition"]}
        onChange={(reviewCondition) => {
          set({ commitment: { ...c, reviewCondition } });
        }}
      />
    </>
  );
}
