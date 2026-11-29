import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import {
  AssessmentJudgment,
  CommitmentState,
  OutcomeState,
  RecordSchema,
  RelationKind,
  ResourceType,
  StrategyState,
  type Record as RecordMessage,
} from "../gen/horizon/v1/resources_pb";
import { ContextSection, GetContextResponseSchema, GetRoadmapResponseSchema } from "../gen/horizon/v1/service_pb";
import { arrange } from "./direction";

const outcome = (id: string, state: OutcomeState) =>
  create(RecordSchema, { id, title: `outcome ${id}`, payload: { case: "outcome", value: { state, desiredCondition: "d" } } });
const strategy = (id: string, state: StrategyState) =>
  create(RecordSchema, { id, title: `strategy ${id}`, payload: { case: "strategy", value: { state, approach: "a" } } });
const commitment = (id: string, state: CommitmentState, targetId: string) =>
  create(RecordSchema, { id, title: `commitment ${id}`, payload: { case: "commitment", value: { state, targetId, scope: "s" } } });

const items = (rs: RecordMessage[]) => rs.map((r) => ({ resource: { resource: { case: "record" as const, value: r } } }));

function context(sections: { section: ContextSection; records?: RecordMessage[]; omitted?: number }[], extra: object[] = []) {
  return create(GetContextResponseSchema, {
    sections: [...sections.map((s) => ({ section: s.section, items: items(s.records ?? []), omitted: s.omitted ?? 0 })), ...extra],
  });
}

const advances = (from: string, to: string) => ({
  kind: { case: "relation" as const, value: RelationKind.ADVANCES },
  from: { type: ResourceType.RECORD, id: from },
  to: { type: ResourceType.RECORD, id: to },
});

const o1 = outcome("O1", OutcomeState.PURSUING);
const o2 = outcome("O2", OutcomeState.PURSUING);
const o3 = outcome("O3", OutcomeState.PROPOSED);
const o4 = outcome("O4", OutcomeState.PURSUING);
const s1 = strategy("S1", StrategyState.SELECTED);

const ctx = context(
  [
    // Context order is newest first; the roadmap's order wins over it.
    { section: ContextSection.OUTCOMES, records: [o4, o3, o2, o1] },
    { section: ContextSection.STRATEGIES, records: [s1] },
    {
      section: ContextSection.COMMITMENTS,
      records: [commitment("C1", CommitmentState.ACTIVE, "O1"), commitment("C2", CommitmentState.PAUSED, "S1"), commitment("C3", CommitmentState.PROPOSED, "O4")],
      omitted: 2,
    },
  ],
  [
    {
      section: ContextSection.ASSESSMENTS,
      items: [{ resource: { resource: { case: "assessment" as const, value: { outcomeId: "O2", judgment: AssessmentJudgment.PARTLY_MET } } } }],
    },
  ],
);

const roadmap = create(GetRoadmapResponseSchema, {
  entries: [
    { subject: o2, placement: { pinned: true } },
    { subject: o1, placement: { pinned: false } },
    { subject: s1 },
    { subject: o3 },
    // A pinned subject that is no longer current is not direction.
    { subject: outcome("O9", OutcomeState.ACHIEVED), placement: { pinned: true } },
  ],
  sequencing: [advances("S1", "O2")],
});

describe("arranging the overview", () => {
  it("puts pins first, then follows the roadmap's order, then the context's", () => {
    const d = arrange(ctx, roadmap);
    expect(d.pinned.map((r) => r.id)).toEqual(["O2"]);
    expect(d.pursuing.map((r) => r.id)).toEqual(["O1", "O4"]);
    expect(d.considered.map((r) => r.id)).toEqual(["O3"]);
    expect(d.strategies.map((r) => r.id)).toEqual(["S1"]);
  });

  it("is the same arrangement on every call over the same data", () => {
    const ids = (d: ReturnType<typeof arrange>) => [d.pinned, d.pursuing, d.considered, d.strategies, d.active, d.paused].map((rs) => rs.map((r) => r.id));
    expect(ids(arrange(ctx, roadmap))).toEqual(ids(arrange(ctx, roadmap)));
  });

  it("never counts a proposed commitment as active or paused", () => {
    const d = arrange(ctx, roadmap);
    expect(d.active.map((r) => r.id)).toEqual(["C1"]);
    expect(d.paused.map((r) => r.id)).toEqual(["C2"]);
    expect(d.allocations("O4")).toEqual([]);
  });

  it("allocates an outcome through a commitment aimed at it or at a strategy that advances it", () => {
    const d = arrange(ctx, roadmap);
    expect(d.allocations("O1").map((a) => [a.commitment.id, a.via])).toEqual([["C1", undefined]]);
    expect(d.allocations("O2").map((a) => [a.commitment.id, a.via])).toEqual([["C2", "S1"]]);
    expect(d.allocations("O3")).toEqual([]);
  });

  it("allocates through a strategy or outcome the scope does not hold, by its advances link alone", () => {
    // In an area, the strategy may belong only to another area: the
    // roadmap still carries its link, since the outcome's end is here.
    const ctxHere = context([
      { section: ContextSection.OUTCOMES, records: [o1] },
      { section: ContextSection.COMMITMENTS, records: [commitment("C9", CommitmentState.ACTIVE, "S-elsewhere"), commitment("C8", CommitmentState.ACTIVE, "O-elsewhere")] },
    ]);
    const here = create(GetRoadmapResponseSchema, { entries: [{ subject: o1 }], sequencing: [advances("S-elsewhere", "O1"), advances("O-elsewhere", "O1")] });
    const d = arrange(ctxHere, here);
    expect(d.allocations("O1").map((a) => [a.commitment.id, a.via])).toEqual([
      ["C9", "S-elsewhere"],
      ["C8", "O-elsewhere"],
    ]);
  });

  it("keeps each outcome's latest assessment and each section's omissions", () => {
    const d = arrange(ctx, roadmap);
    expect(d.assessment("O2")?.judgment).toBe(AssessmentJudgment.PARTLY_MET);
    expect(d.assessment("O1")).toBeUndefined();
    expect(d.omitted[ContextSection.COMMITMENTS]).toBe(2);
  });

  it("shows no pins from a roadmap that is not the scope's own", () => {
    const d = arrange(ctx, roadmap, false);
    expect(d.pinned).toEqual([]);
    expect(d.pursuing.map((r) => r.id)).toEqual(["O2", "O1", "O4"]);
  });
});
