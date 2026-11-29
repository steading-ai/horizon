import type { MessageInitShape } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { instantOf, wallOf } from "../../lib/zones";

import {
  ActorKind,
  AllocationIntent,
  CommitmentState,
  ComparisonOperator,
  OutcomeMode,
  OutcomeScale,
  type Record as RecordMessage,
} from "../../gen/horizon/v1/resources_pb";
import type { RecordPatchSchema } from "../../gen/horizon/v1/mutations_pb";

// A Draft is a record's editable content as form fields hold it, plain
// strings and lists. patchOf turns an edited draft back into an
// UpdateRecord patch with its masks, naming only what changed.

export interface OpenQuestionDraft {
  id: string;
  question: string;
  resolved: boolean;
}

export interface CriterionDraft {
  id: string;
  description: string;
  unit: string;
  operator: ComparisonOperator;
  value: string;
}

export interface Draft {
  title: string;
  body: string;
  tags: string;
  interest?: { focus: string };
  inquiry?: { question: string; openQuestions: OpenQuestionDraft[] };
  outcome?: {
    desiredCondition: string;
    mode: OutcomeMode;
    scale: OutcomeScale;
    targetDate: string;
    reviewCondition: string;
    criteria: CriterionDraft[];
  };
  strategy?: { approach: string; assumptions: { id: string; statement: string }[]; reviewConditions: string[] };
  commitment?: {
    targetId: string;
    scope: string;
    ownerName: string;
    ownerKind: ActorKind;
    periodStart: string;
    periodEnd: string;
    reviewCondition: string;
    allocations: AllocationDraft[];
  };
}

/**
 * AllocationDraft is one allocation as the editor holds it: its amount as
 * typed, its period as wall-clock times ("2026-11-01T00:00") in a named
 * time zone, which saving turns into instants.
 */
export interface AllocationDraft {
  /** id is the allocation's stable ID; empty for a new one, which the service names. */
  id: string;
  resource: string;
  amount: string;
  unit: string;
  intent: AllocationIntent;
  periodStart: string;
  periodEnd: string;
  periodZone: string;
}

/** dateOnly is a timestamp as a date input holds it, in UTC. */
function dateOnly(ts: Parameters<typeof timestampDate>[0] | undefined): string {
  return ts ? timestampDate(ts).toISOString().slice(0, 10) : "";
}

/** draftOf is a record's editable content. */
export function draftOf(r: RecordMessage): Draft {
  const d: Draft = { title: r.title, body: r.body, tags: r.tags.join(", ") };
  const p = r.payload;
  switch (p.case) {
    case "interest":
      d.interest = { focus: p.value.focus ?? "" };
      break;
    case "inquiry":
      d.inquiry = {
        question: p.value.question,
        openQuestions: p.value.openQuestions.map((q) => ({ id: q.id, question: q.question, resolved: q.resolved })),
      };
      break;
    case "outcome":
      d.outcome = {
        desiredCondition: p.value.desiredCondition,
        mode: p.value.mode,
        scale: p.value.scale,
        targetDate: p.value.targetDate ?? "",
        reviewCondition: p.value.reviewCondition ?? "",
        criteria: p.value.criteria.map((c) => ({
          id: c.id,
          description: c.description,
          unit: c.unit,
          operator: c.target?.operator ?? ComparisonOperator.UNSPECIFIED,
          value: c.target?.decimalValue ?? "",
        })),
      };
      break;
    case "strategy":
      d.strategy = {
        approach: p.value.approach,
        assumptions: p.value.assumptions.map((a) => ({ id: a.id, statement: a.statement })),
        reviewConditions: [...p.value.reviewConditions],
      };
      break;
    case "commitment":
      d.commitment = {
        targetId: p.value.targetId,
        scope: p.value.scope,
        ownerName: p.value.owner?.name ?? "",
        ownerKind: p.value.owner?.kind ?? ActorKind.PERSON,
        periodStart: dateOnly(p.value.period?.start),
        periodEnd: dateOnly(p.value.period?.end),
        reviewCondition: p.value.reviewCondition ?? "",
        allocations: p.value.allocations.map((a) => ({
          id: a.id,
          resource: a.resource,
          amount: a.amount ?? "",
          unit: a.unit,
          intent: a.intent,
          periodStart: a.period?.start ? wallOf(timestampDate(a.period.start)) : "",
          periodEnd: a.period?.end ? wallOf(timestampDate(a.period.end)) : "",
          periodZone: "UTC",
        })),
      };
      break;
    default:
      break;
  }
  return d;
}

export interface Patch {
  patch: MessageInitShape<typeof RecordPatchSchema>;
  update: string[];
  clear: string[];
}

function tagsOf(s: string): string[] {
  return s
    .split(",")
    .map((t) => t.trim())
    .filter((t) => t !== "");
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/**
 * patchOf is the patch that turns base into draft, or null when nothing
 * changed. A required field is always updated, even emptied, so the server
 * can say why at that field; an optional one emptied is cleared. Changing
 * an investing commitment's target or scope re-supplies its authority
 * basis, which the domain requires of such a revision.
 */
export function patchOf(rec: RecordMessage, base: Draft, draft: Draft): Patch | null {
  const patch: Patch["patch"] = {};
  const update: string[] = [];
  const clear: string[] = [];
  const set = (path: string, changed: boolean, empty: boolean, optional: boolean) => {
    if (!changed) return false;
    if (empty && optional) clear.push(path);
    else update.push(path);
    return !(empty && optional);
  };

  if (set("title", base.title !== draft.title, false, false)) patch.title = draft.title;
  if (set("body", base.body !== draft.body, false, false)) patch.body = draft.body;
  if (set("tags", !same(tagsOf(base.tags), tagsOf(draft.tags)), false, false)) patch.tags = tagsOf(draft.tags);

  if (base.interest && draft.interest) {
    const focus = draft.interest.focus.trim();
    if (set("interest.focus", base.interest.focus !== draft.interest.focus, focus === "", true)) {
      patch.payload = { case: "interest", value: { focus } };
    }
  }
  if (base.inquiry && draft.inquiry) {
    const v: NonNullable<Extract<Patch["patch"]["payload"], { case: "inquiry" }>["value"]> = {};
    if (set("inquiry.question", base.inquiry.question !== draft.inquiry.question, false, false)) v.question = draft.inquiry.question;
    if (set("inquiry.open_questions", !same(base.inquiry.openQuestions, draft.inquiry.openQuestions), false, false)) {
      v.openQuestions = draft.inquiry.openQuestions.filter((q) => q.question.trim() !== "");
    }
    if (Object.keys(v).length > 0) patch.payload = { case: "inquiry", value: v };
  }
  if (base.outcome && draft.outcome) {
    const b = base.outcome;
    const d = draft.outcome;
    const v: NonNullable<Extract<Patch["patch"]["payload"], { case: "outcome" }>["value"]> = {};
    if (set("outcome.desired_condition", b.desiredCondition !== d.desiredCondition, false, false)) v.desiredCondition = d.desiredCondition;
    if (set("outcome.mode", b.mode !== d.mode, false, false)) v.mode = d.mode;
    if (set("outcome.scale", b.scale !== d.scale, d.scale === OutcomeScale.UNSPECIFIED, true)) v.scale = d.scale;
    if (set("outcome.target_date", b.targetDate !== d.targetDate, d.targetDate === "", true)) v.targetDate = d.targetDate;
    if (set("outcome.review_condition", b.reviewCondition !== d.reviewCondition, d.reviewCondition.trim() === "", true)) v.reviewCondition = d.reviewCondition;
    if (set("outcome.criteria", !same(b.criteria, d.criteria), false, false)) {
      // A criterion keeps its ID only while it means the same: a new unit
      // or target is a new criterion (docs/domain-model.md §4), so it goes
      // without one and the server assigns it.
      const meaningOf = (c: CriterionDraft) => JSON.stringify([c.unit, c.operator, c.value.trim()]);
      v.criteria = d.criteria
        .filter((c) => c.description.trim() !== "")
        .map((c) => ({
          id: b.criteria.some((old) => old.id === c.id && meaningOf(old) === meaningOf(c)) ? c.id : "",
          description: c.description,
          unit: c.unit,
          ...(c.operator !== ComparisonOperator.UNSPECIFIED && c.value.trim() !== "" ? { target: { operator: c.operator, decimalValue: c.value.trim() } } : {}),
        }));
    }
    if (Object.keys(v).length > 0) patch.payload = { case: "outcome", value: v };
  }
  if (base.strategy && draft.strategy) {
    const v: NonNullable<Extract<Patch["patch"]["payload"], { case: "strategy" }>["value"]> = {};
    if (set("strategy.approach", base.strategy.approach !== draft.strategy.approach, false, false)) v.approach = draft.strategy.approach;
    if (set("strategy.assumptions", !same(base.strategy.assumptions, draft.strategy.assumptions), false, false)) {
      v.assumptions = draft.strategy.assumptions.filter((a) => a.statement.trim() !== "");
    }
    if (set("strategy.review_conditions", !same(base.strategy.reviewConditions, draft.strategy.reviewConditions), false, false)) {
      v.reviewConditions = draft.strategy.reviewConditions.map((c) => c.trim()).filter((c) => c !== "");
    }
    if (Object.keys(v).length > 0) patch.payload = { case: "strategy", value: v };
  }
  if (base.commitment && draft.commitment && rec.payload.case === "commitment") {
    const b = base.commitment;
    const d = draft.commitment;
    const v: NonNullable<Extract<Patch["patch"]["payload"], { case: "commitment" }>["value"]> = {};
    const target = set("commitment.target_id", b.targetId !== d.targetId, false, false);
    if (target) v.targetId = d.targetId;
    const scope = set("commitment.scope", b.scope !== d.scope, false, false);
    if (scope) v.scope = d.scope;
    if (set("commitment.owner", b.ownerName !== d.ownerName || b.ownerKind !== d.ownerKind, d.ownerName.trim() === "", true)) {
      v.owner = { name: d.ownerName.trim(), kind: d.ownerKind };
    }
    if (set("commitment.period", b.periodStart !== d.periodStart || b.periodEnd !== d.periodEnd, d.periodStart === "" && d.periodEnd === "", true)) {
      // A side not edited keeps its exact time; an edited one is that date
      // at the start of the day, in UTC.
      const old = rec.payload.value.period;
      const side = (edited: string, was: string, ts: typeof old extends undefined ? never : NonNullable<typeof old>["start"]) =>
        edited === was && ts ? ts : edited ? timestampFromDate(new Date(`${edited}T00:00:00Z`)) : undefined;
      const start = side(d.periodStart, b.periodStart, old?.start);
      const end = side(d.periodEnd, b.periodEnd, old?.end);
      v.period = { ...(start ? { start } : {}), ...(end ? { end } : {}) };
    }
    if (set("commitment.review_condition", b.reviewCondition !== d.reviewCondition, d.reviewCondition.trim() === "", true)) v.reviewCondition = d.reviewCondition;
    // An allocation keeps its ID when it is revised; its period keeps the
    // exact time on a side not edited, as the commitment's does.
    // Allocations differ by what they declare: a period is compared by the
    // instants it names, so re-expressing it in another zone is no change.
    const meaning = (list: AllocationDraft[]) =>
      JSON.stringify(
        list.map((a) => ({ ...a, periodStart: instantOf(a.periodStart, a.periodZone)?.getTime() ?? a.periodStart, periodEnd: instantOf(a.periodEnd, a.periodZone)?.getTime() ?? a.periodEnd, periodZone: "" })),
      );
    const allocations = set("commitment.allocations", meaning(b.allocations) !== meaning(d.allocations), false, false);
    if (allocations) {
      const was = rec.payload.value.allocations;
      v.allocations = d.allocations.map((a) => {
        const old = was.find((x) => x.id === a.id && a.id !== "");
        const before = b.allocations.find((x) => x.id === a.id && a.id !== "");
        // A side left as it was keeps its exact instant; one edited, or one
        // whose zone changed, is that wall-clock time in the zone named.
        const unchanged = (edited: string, prior: string | undefined) =>
          prior !== undefined && before !== undefined && edited !== "" && instantOf(edited, a.periodZone)?.getTime() === instantOf(prior, before.periodZone)?.getTime();
        const side = (edited: string, prior: string | undefined, ts: Timestamp | undefined) => {
          if (unchanged(edited, prior) && ts) return ts;
          const at = edited ? instantOf(edited, a.periodZone) : undefined;
          return at ? timestampFromDate(at) : undefined;
        };
        const start = side(a.periodStart, before?.periodStart, old?.period?.start);
        const end = side(a.periodEnd, before?.periodEnd, old?.period?.end);
        return {
          id: a.id,
          resource: a.resource.trim(),
          ...(a.amount.trim() ? { amount: a.amount.trim() } : {}),
          unit: a.unit.trim(),
          intent: a.intent,
          ...(start || end ? { period: { ...(start ? { start } : {}), ...(end ? { end } : {}) } } : {}),
        };
      });
    }
    const investing = [CommitmentState.ACTIVE, CommitmentState.PAUSED].includes(rec.payload.value.state);
    // Revising what an investing commitment invests in, or how much,
    // supplies its authority basis again (docs/domain-model.md §4).
    if ((target || scope || allocations) && investing && rec.payload.value.authorityBasis) {
      update.push("commitment.authority_basis");
      v.authorityBasis = rec.payload.value.authorityBasis;
    }
    if (Object.keys(v).length > 0) patch.payload = { case: "commitment", value: v };
  }

  if (update.length === 0 && clear.length === 0) return null;
  return { patch, update, clear };
}

export { ActorKind, ComparisonOperator, OutcomeMode, OutcomeScale };

/** problems are what a draft gets wrong before it is sent, by field. */
export type Problems = Partial<Record<string, string>>;

const decimal = /^[0-9]+(\.[0-9]+)?$/;

/**
 * validate finds what the server would refuse and the person can fix in
 * place, so it is shown on the row rather than after a round trip: a
 * criterion with a target but no value, a value but no target, a value that
 * is not a plain decimal, or details but no description.
 */
export function validate(d: Draft): Problems {
  const out: Problems = {};
  d.outcome?.criteria.forEach((c, i) => {
    const key = `outcome.criteria[${i}]`;
    const value = c.value.trim();
    if (c.description.trim() === "" && (c.unit !== "" || value !== "" || c.operator !== ComparisonOperator.UNSPECIFIED)) {
      out[key] = "A criterion needs a description.";
    } else if (c.operator !== ComparisonOperator.UNSPECIFIED && value === "") {
      out[key] = "Give the target a value, or choose no numeric target.";
    } else if (value !== "" && !decimal.test(value)) {
      out[key] = `${value} is not a plain number; write it like 30 or 1.5.`;
    }
  });
  d.commitment?.allocations.forEach((a, i) => {
    const key = `commitment.allocations[${i}]`;
    const amount = a.amount.trim();
    if (a.resource.trim() === "" || a.unit.trim() === "") {
      out[key] = "An allocation names its resource and its unit, such as agent-compute in tokens.";
    } else if (amount !== "" && !decimal.test(amount)) {
      out[key] = `${amount} is not a plain, nonnegative number; write it like 3000000 or 0.10. Leave it empty if the amount is unspecified.`;
    } else if ((a.periodStart && !instantOf(a.periodStart, a.periodZone)) || (a.periodEnd && !instantOf(a.periodEnd, a.periodZone))) {
      out[key] = `Give the period's start and end as a date and time that occurs in ${a.periodZone}; a time the clocks skip does not.`;
    } else if (a.periodStart && a.periodEnd && (instantOf(a.periodEnd, a.periodZone)?.getTime() ?? 0) <= (instantOf(a.periodStart, a.periodZone)?.getTime() ?? 0)) {
      out[key] = "The period ends before it starts; the end is exclusive, so it must be later.";
    }
  });
  return out;
}

/** paths are every field a draft holds, as an update mask names it. */
export const paths = [
  "title",
  "body",
  "tags",
  "interest.focus",
  "inquiry.question",
  "inquiry.open_questions",
  "outcome.desired_condition",
  "outcome.mode",
  "outcome.scale",
  "outcome.target_date",
  "outcome.review_condition",
  "outcome.criteria",
  "strategy.approach",
  "strategy.assumptions",
  "strategy.review_conditions",
  "commitment.target_id",
  "commitment.scope",
  "commitment.owner",
  "commitment.period",
  "commitment.review_condition",
  "commitment.allocations",
] as const;

/** Path is one field of a draft. */
export type Path = (typeof paths)[number];

/** fieldsOf is where each path lives in a draft: its holder and its keys. */
const fieldsOf: Record<Path, [keyof Draft | null, string[]]> = {
  title: [null, ["title"]],
  body: [null, ["body"]],
  tags: [null, ["tags"]],
  "interest.focus": ["interest", ["focus"]],
  "inquiry.question": ["inquiry", ["question"]],
  "inquiry.open_questions": ["inquiry", ["openQuestions"]],
  "outcome.desired_condition": ["outcome", ["desiredCondition"]],
  "outcome.mode": ["outcome", ["mode"]],
  "outcome.scale": ["outcome", ["scale"]],
  "outcome.target_date": ["outcome", ["targetDate"]],
  "outcome.review_condition": ["outcome", ["reviewCondition"]],
  "outcome.criteria": ["outcome", ["criteria"]],
  "strategy.approach": ["strategy", ["approach"]],
  "strategy.assumptions": ["strategy", ["assumptions"]],
  "strategy.review_conditions": ["strategy", ["reviewConditions"]],
  "commitment.target_id": ["commitment", ["targetId"]],
  "commitment.scope": ["commitment", ["scope"]],
  "commitment.owner": ["commitment", ["ownerName", "ownerKind"]],
  "commitment.period": ["commitment", ["periodStart", "periodEnd"]],
  "commitment.review_condition": ["commitment", ["reviewCondition"]],
  "commitment.allocations": ["commitment", ["allocations"]],
};

/** fieldValue is a field's value in a draft, for comparing. */
export function fieldValue(d: Draft, path: Path): unknown {
  const [holder, keys] = fieldsOf[path];
  const h = (holder ? d[holder] : d) as Record<string, unknown> | undefined;
  if (!h) return undefined;
  return keys.length === 1 ? h[keys[0] ?? ""] : keys.map((k) => h[k]);
}

function setField(d: Draft, from: Draft, path: Path): Draft {
  const [holder, keys] = fieldsOf[path];
  if (!holder) {
    const out = { ...d } as Record<string, unknown>;
    for (const k of keys) out[k] = (from as unknown as Record<string, unknown>)[k];
    return out as unknown as Draft;
  }
  const src = from[holder] as Record<string, unknown> | undefined;
  const dst = d[holder] as Record<string, unknown> | undefined;
  if (!src || !dst) return d;
  const next = { ...dst };
  for (const k of keys) next[k] = src[k];
  return { ...d, [holder]: next };
}

/**
 * conflicts are the fields both the draft and the saved version changed
 * from the draft's base, and that now differ: what the person must decide.
 */
export function conflicts(base: Draft, draft: Draft, theirs: Draft): Path[] {
  return paths.filter((p) => {
    const b = JSON.stringify(fieldValue(base, p));
    const mine = JSON.stringify(fieldValue(draft, p));
    const saved = JSON.stringify(fieldValue(theirs, p));
    return mine !== b && saved !== b && mine !== saved;
  });
}

/**
 * rebase moves a draft onto a newer saved version: each field the person
 * did not change takes the saved value, and each they did keeps theirs, so
 * a retry never undoes what someone else saved to other fields.
 */
export function rebase(base: Draft, draft: Draft, theirs: Draft): Draft {
  let out = draft;
  for (const p of paths) {
    if (JSON.stringify(fieldValue(draft, p)) === JSON.stringify(fieldValue(base, p))) out = setField(out, theirs, p);
  }
  return out;
}

/** labels name each field a draft holds, as a person reads it. */
export const labels: Record<Path, string> = {
  title: "Title",
  body: "Body",
  tags: "Tags",
  "interest.focus": "Focus",
  "inquiry.question": "Question",
  "inquiry.open_questions": "Open questions",
  "outcome.desired_condition": "Desired condition",
  "outcome.mode": "Mode",
  "outcome.scale": "Scale",
  "outcome.target_date": "Target date",
  "outcome.review_condition": "Review condition",
  "outcome.criteria": "Criteria",
  "strategy.approach": "Approach",
  "strategy.assumptions": "Assumptions",
  "strategy.review_conditions": "Review conditions",
  "commitment.target_id": "Target",
  "commitment.scope": "Scope",
  "commitment.owner": "Owner",
  "commitment.period": "Period",
  "commitment.review_condition": "Review condition",
  "commitment.allocations": "Allocations",
};
