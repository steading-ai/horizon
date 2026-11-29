import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import { AllocationIntent, CommitmentState, ComparisonOperator, OutcomeMode, RecordSchema } from "../../gen/horizon/v1/resources_pb";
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

describe("a commitment's allocations", () => {
  const active = create(RecordSchema, {
    title: "Invest",
    payload: {
      case: "commitment",
      value: {
        state: CommitmentState.ACTIVE,
        targetId: "T",
        scope: "S",
        authorityBasis: { explanation: "Decided" },
        allocations: [{ id: "A1", resource: "agent-compute", amount: "1000", unit: "tokens", intent: AllocationIntent.LIMIT }],
      },
    },
  });

  it("keep their IDs when an amount is revised, and supply the basis again for an active commitment", () => {
    const base = draftOf(active);
    const c = need(base.commitment);
    const changed = { ...base, commitment: { ...c, allocations: c.allocations.map((a) => ({ ...a, amount: "2000" })) } };
    const p = need(patchOf(active, base, changed) ?? undefined);
    expect(p.update).toEqual(["commitment.allocations", "commitment.authority_basis"]);
    const v = p.patch.payload?.case === "commitment" ? p.patch.payload.value : undefined;
    expect(v?.allocations?.[0]).toMatchObject({ id: "A1", amount: "2000", unit: "tokens" });
    expect(v?.authorityBasis).toMatchObject({ explanation: "Decided" });
  });

  it("leave an empty amount unspecified, and catch a missing unit or a backward period", () => {
    const base = draftOf(active);
    const c = need(base.commitment);
    const blank = { id: "", resource: "hosting", amount: "", unit: "USD", intent: AllocationIntent.LIMIT, periodStart: "", periodEnd: "", periodZone: "UTC" };
    const p = need(patchOf(active, base, { ...base, commitment: { ...c, allocations: [...c.allocations, blank] } }) ?? undefined);
    const v = p.patch.payload?.case === "commitment" ? p.patch.payload.value : undefined;
    expect(v?.allocations?.[1]).not.toHaveProperty("amount");
    expect(validate({ ...base, commitment: { ...c, allocations: [{ ...blank, unit: "" }] } })["commitment.allocations[0]"]).toMatch(/resource and its unit/);
    expect(validate({ ...base, commitment: { ...c, allocations: [{ ...blank, periodStart: "2026-12-01T00:00", periodEnd: "2026-11-01T00:00" }] } })["commitment.allocations[0]"]).toMatch(/ends before/);
    // Within one day, by the hour: valid.
    expect(validate({ ...base, commitment: { ...c, allocations: [{ ...blank, periodStart: "2026-01-01T10:00", periodEnd: "2026-01-01T20:00" }] } })).toEqual({});
    expect(validate({ ...base, commitment: { ...c, allocations: [{ ...blank, amount: "-3" }] } })["commitment.allocations[0]"]).toMatch(/nonnegative/);
  });
});

describe("an allocation's period", () => {
  const timed = create(RecordSchema, {
    title: "Invest",
    payload: {
      case: "commitment",
      value: {
        state: CommitmentState.PROPOSED,
        targetId: "T",
        scope: "S",
        allocations: [
          {
            id: "A1",
            resource: "compute",
            amount: "1",
            unit: "tokens",
            intent: AllocationIntent.LIMIT,
            period: { start: timestampFromDate(new Date("2026-01-01T10:00:30Z")), end: timestampFromDate(new Date("2026-01-01T20:00:00Z")) },
          },
        ],
      },
    },
  });

  it("keeps its exact instants when only the amount changes, and is the zone's wall-clock time when edited", () => {
    const base = draftOf(timed);
    const c = need(base.commitment);
    expect(c.allocations[0]).toMatchObject({ periodStart: "2026-01-01T10:00", periodEnd: "2026-01-01T20:00", periodZone: "UTC" });
    const amount = need(patchOf(timed, base, { ...base, commitment: { ...c, allocations: c.allocations.map((a) => ({ ...a, amount: "2" })) } }) ?? undefined);
    const kept = amount.patch.payload?.case === "commitment" ? amount.patch.payload.value.allocations?.[0]?.period : undefined;
    expect(kept?.start).toEqual(timestampFromDate(new Date("2026-01-01T10:00:30Z")));

    const berlin = need(
      patchOf(timed, base, {
        ...base,
        commitment: { ...c, allocations: c.allocations.map((a) => ({ ...a, periodStart: "2026-11-01T00:00", periodEnd: "2026-12-01T00:00", periodZone: "Europe/Berlin" })) },
      }) ?? undefined,
    );
    const moved = berlin.patch.payload?.case === "commitment" ? berlin.patch.payload.value.allocations?.[0]?.period : undefined;
    expect(moved?.start).toEqual(timestampFromDate(new Date("2026-10-31T23:00:00Z")));
    expect(moved?.end).toEqual(timestampFromDate(new Date("2026-11-30T23:00:00Z")));

    // The same instants re-expressed in Berlin are no change.
    const same = { ...base, commitment: { ...c, allocations: c.allocations.map((a) => ({ ...a, periodStart: "2026-01-01T11:00", periodEnd: "2026-01-01T21:00", periodZone: "Europe/Berlin" })) } };
    expect(patchOf(timed, base, same)).toBeNull();
  });
});
