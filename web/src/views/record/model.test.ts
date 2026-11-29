import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import { CommitmentState, ComparisonOperator, OutcomeMode, RecordSchema } from "../../gen/horizon/v1/resources_pb";
import { conflicts, draftOf, patchOf, rebase, validate } from "./model";

/** need is a value the spec expects present. */
function need<T>(v: T | undefined): T {
  if (v === undefined) throw new Error("expected a value");
  return v;
}

const outcome = create(RecordSchema, {
  title: "Keep the archive recoverable",
  payload: { case: "outcome", value: { desiredCondition: "Restores work", mode: OutcomeMode.MAINTAIN, targetDate: "2027-01-01" } },
});

describe("a draft of a record", () => {
  it("patches only what changed", () => {
    const base = draftOf(outcome);
    expect(patchOf(outcome, base, base)).toBeNull();
    const p = patchOf(outcome, base, { ...base, title: "Keep it recoverable" });
    expect(p?.update).toEqual(["title"]);
    expect(p?.clear).toEqual([]);
    expect(p?.patch.title).toBe("Keep it recoverable");
  });

  it("clears an optional field emptied, but updates a required one even empty", () => {
    const base = draftOf(outcome);
    const cleared = patchOf(outcome, base, { ...base, outcome: { ...need(base.outcome), targetDate: "", desiredCondition: "" } });
    expect(cleared?.clear).toEqual(["outcome.target_date"]);
    expect(cleared?.update).toEqual(["outcome.desired_condition"]);
  });

  it("splits tags on commas and ignores a change of spacing", () => {
    const tagged = create(RecordSchema, { title: "t", tags: ["a", "b"], payload: { case: "interest", value: {} } });
    const base = draftOf(tagged);
    expect(base.tags).toBe("a, b");
    expect(patchOf(tagged, base, { ...base, tags: "a,b" })).toBeNull();
    expect(patchOf(tagged, base, { ...base, tags: "a, c" })?.patch.tags).toEqual(["a", "c"]);
  });

  it("re-supplies an investing commitment's authority basis when its target or scope changes", () => {
    const active = create(RecordSchema, {
      title: "Invest",
      payload: {
        case: "commitment",
        value: { state: CommitmentState.ACTIVE, targetId: "T", scope: "Old", authorityBasis: { explanation: "Decided", decisionIds: ["D"] } },
      },
    });
    const base = draftOf(active);
    const p = patchOf(active, base, { ...base, commitment: { ...need(base.commitment), scope: "New" } });
    expect(p?.update).toEqual(["commitment.scope", "commitment.authority_basis"]);
    const owner = patchOf(active, base, { ...base, commitment: { ...need(base.commitment), ownerName: "Someone" } });
    expect(owner?.update).toEqual(["commitment.owner"]);
  });
});

describe("a draft against a newer saved version", () => {
  const rec = create(RecordSchema, {
    title: "Original",
    body: "orig body",
    payload: { case: "outcome", value: { desiredCondition: "It holds", mode: OutcomeMode.ACHIEVE } },
  });

  it("takes the saved value for every field the person left alone", () => {
    const base = draftOf(rec);
    const draft = { ...base, title: "Mine" };
    const theirs = { ...base, body: "THEIR NEW BODY" };
    const merged = rebase(base, draft, theirs);
    expect(merged.title).toBe("Mine");
    expect(merged.body).toBe("THEIR NEW BODY");
    expect(conflicts(base, draft, theirs)).toEqual([]);
    expect(patchOf(rec, theirs, merged)?.update).toEqual(["title"]);
  });

  it("names a field both changed differently as the conflict", () => {
    const base = draftOf(rec);
    const draft = { ...base, outcome: { ...need(base.outcome), desiredCondition: "Mine" } };
    const theirs = { ...base, outcome: { ...need(base.outcome), desiredCondition: "Theirs" } };
    expect(conflicts(base, draft, theirs)).toEqual(["outcome.desired_condition"]);
    expect(rebase(base, draft, theirs).outcome?.desiredCondition).toBe("Mine");
  });
});

describe("criteria", () => {
  const rec = create(RecordSchema, {
    title: "t",
    payload: {
      case: "outcome",
      value: {
        desiredCondition: "x",
        criteria: [{ id: "C1", description: "Restore time", unit: "minutes", target: { operator: ComparisonOperator.LTE, decimalValue: "30" } }],
      },
    },
  });

  it("keep their ID for a new description, and lose it for a new target or unit", () => {
    const base = draftOf(rec);
    const c = need(need(base.outcome).criteria[0]);
    const reworded = { ...base, outcome: { ...need(base.outcome), criteria: [{ ...c, description: "Time to restore" }] } };
    const p1 = patchOf(rec, base, reworded)?.patch.payload;
    expect(p1?.case === "outcome" ? p1.value.criteria?.[0]?.id : null).toBe("C1");
    const retargeted = { ...base, outcome: { ...need(base.outcome), criteria: [{ ...c, value: "45" }] } };
    const p2 = patchOf(rec, base, retargeted)?.patch.payload;
    expect(p2?.case === "outcome" ? p2.value.criteria?.[0]?.id : null).toBe("");
  });

  it("are checked on the row before they are sent", () => {
    const base = draftOf(rec);
    const c = need(need(base.outcome).criteria[0]);
    const with_ = (row: Partial<typeof c>) => validate({ ...base, outcome: { ...need(base.outcome), criteria: [{ ...c, ...row }] } });
    expect(with_({})).toEqual({});
    expect(with_({ value: "" })["outcome.criteria[0]"]).toContain("value");
    expect(with_({ value: "1,5" })["outcome.criteria[0]"]).toContain("plain number");
    expect(with_({ description: "" })["outcome.criteria[0]"]).toContain("description");
  });
});

describe("a commitment's period", () => {
  it("keeps the exact time of the side that was not edited", () => {
    const rec = create(RecordSchema, {
      title: "c",
      payload: { case: "commitment", value: { targetId: "T", scope: "s", period: { start: timestampFromDate(new Date("2027-01-01T09:30:00Z")) } } },
    });
    const base = draftOf(rec);
    const p = patchOf(rec, base, { ...base, commitment: { ...need(base.commitment), periodEnd: "2027-06-30" } })?.patch.payload;
    const period = p?.case === "commitment" ? p.value.period : undefined;
    const iso = (t: { seconds?: bigint } | undefined) => new Date(Number(t?.seconds ?? 0n) * 1000).toISOString();
    expect(iso(period?.start)).toBe("2027-01-01T09:30:00.000Z");
    expect(iso(period?.end)).toBe("2027-06-30T00:00:00.000Z");
  });
});
