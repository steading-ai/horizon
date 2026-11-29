import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { RelationKind } from "../gen/horizon/v1/resources_pb";
import { RelationRuleSchema } from "../gen/horizon/v1/service_pb";
import { allowedKinds } from "./relations";

// The table of docs/domain-model.md §8, as GetCapabilities advertises it.
const rule = (kind: RelationKind, sources: string[], targets: string[], sameKind = false) => create(RelationRuleSchema, { kind, sources, targets, sameKind });
const rules = [
  rule(RelationKind.RELATES_TO, ["record"], ["record"]),
  rule(RelationKind.INFORMS, ["inquiry", "contribution", "assessment", "reference"], ["record"]),
  rule(RelationKind.INSPIRES, ["record", "contribution", "reference"], ["inquiry", "possibility", "outcome", "strategy"]),
  rule(RelationKind.SUPPORTS, ["contribution", "assessment", "reference"], ["record", "contribution"]),
  rule(RelationKind.CHALLENGES, ["contribution", "assessment", "reference"], ["record", "contribution"]),
  rule(RelationKind.ADVANCES, ["outcome", "strategy"], ["outcome"]),
  rule(RelationKind.SUPERSEDES, ["record"], ["record"], true),
  rule(RelationKind.PRECEDES, ["outcome"], ["outcome"]),
];
const rec = (kind: string) => ({ type: "record" as const, kind });

describe("the relation kinds a pair of endpoints allows", () => {
  it("offers only what the rules allow, by kind and type", () => {
    expect(allowedKinds(rules, rec("strategy"), rec("outcome"))).toEqual([RelationKind.RELATES_TO, RelationKind.INSPIRES, RelationKind.ADVANCES]);
    expect(allowedKinds(rules, rec("outcome"), rec("outcome"))).toEqual([
      RelationKind.RELATES_TO,
      RelationKind.INSPIRES,
      RelationKind.ADVANCES,
      RelationKind.SUPERSEDES,
      RelationKind.PRECEDES,
    ]);
    expect(allowedKinds(rules, rec("interest"), rec("commitment"))).toEqual([RelationKind.RELATES_TO]);
    expect(allowedKinds(rules, rec("inquiry"), rec("commitment"))).toEqual([RelationKind.RELATES_TO, RelationKind.INFORMS]);
  });

  it("asks one kind of both ends to supersede", () => {
    expect(allowedKinds(rules, rec("strategy"), rec("inquiry"))).not.toContain(RelationKind.SUPERSEDES);
  });

  it("lets a reference inform, support, or challenge a record, and inspire only what can be inspired", () => {
    const ref = { type: "reference" as const };
    expect(allowedKinds(rules, ref, rec("commitment"))).toEqual([RelationKind.INFORMS, RelationKind.SUPPORTS, RelationKind.CHALLENGES]);
    expect(allowedKinds(rules, ref, rec("outcome"))).toContain(RelationKind.INSPIRES);
  });
});
