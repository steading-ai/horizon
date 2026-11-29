import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { OutcomeState, RecordSchema, RelationKind, ResourceType } from "../gen/horizon/v1/resources_pb";
import { PlacementSource, RoadmapEntrySchema, type RoadmapEntry } from "../gen/horizon/v1/service_pb";
import { groupsOf, movedBefore, placementChange, positionFor, reservedHorizon, sameOrder, sequencingOf } from "./roadmap";

function entry(id: string, source: PlacementSource, horizon?: string, opts: { pinned?: boolean; revision?: bigint } = {}): RoadmapEntry {
  return create(RoadmapEntrySchema, {
    subject: create(RecordSchema, { id, title: id, payload: { case: "outcome", value: { state: OutcomeState.PURSUING } } }),
    source,
    ...(source === PlacementSource.UNSCHEDULED
      ? {}
      : { placement: { id: `P-${id}`, horizon, pinned: opts.pinned ?? false, meta: { revision: opts.revision ?? 1n } } }),
  });
}

const { EXACT, GLOBAL_FALLBACK, UNSCHEDULED } = PlacementSource;
const ids = (es: RoadmapEntry[]) => es.map((e) => e.subject?.id);

describe("grouping a roadmap by horizon", () => {
  it("offers Now, Next, and Later first, then other labels as they appear, then Unscheduled", () => {
    const g = groupsOf([entry("A", EXACT, "Ongoing"), entry("B", EXACT, "Now"), entry("C", GLOBAL_FALLBACK, "Later"), entry("D", UNSCHEDULED), entry("E", EXACT)]);
    expect(g.map((x) => x.label)).toEqual(["Now", "Next", "Later", "Ongoing", "Unscheduled"]);
    expect(g.map((x) => ids(x.entries))).toEqual([["B"], [], ["C"], ["A"], ["D", "E"]]);
  });
});

describe("placing a moved entry", () => {
  it("anchors after the nearest own placement before it, else before the nearest after it", () => {
    const a = entry("A", EXACT, "Now");
    const b = entry("B", EXACT, "Now");
    const c = entry("C", GLOBAL_FALLBACK, "Now");
    expect(positionFor(movedBefore([a, b, c], c, "B"), "C")).toEqual({ position: { case: "afterId", value: "P-A" } });
    expect(positionFor(movedBefore([a, b, c], b, "A"), "B")).toEqual({ position: { case: "beforeId", value: "P-A" } });
  });

  it("never anchors to a pinned entry when it is not pinned, since pins list first whatever their rank", () => {
    const p = entry("P", EXACT, "Now", { pinned: true });
    const a = entry("A", EXACT, "Now");
    const b = entry("B", EXACT, "Now");
    // Shown as [P, A, B]; moving B up crosses A, not the pinned P.
    expect(positionFor(movedBefore([p, a, b], b, "A"), "B")).toEqual({ position: { case: "beforeId", value: "P-A" } });
  });

  it("puts a dropped entry before the row it lands on, whichever way it came, and knows a drop that changes nothing", () => {
    const [a, b, c] = [entry("A", EXACT, "Now"), entry("B", EXACT, "Now"), entry("C", EXACT, "Now")];
    expect(ids(movedBefore([a, b, c], a, "C"))).toEqual(["B", "A", "C"]);
    expect(ids(movedBefore([a, b, c], c, "A"))).toEqual(["C", "A", "B"]);
    expect(ids(movedBefore([a, b, c], a, undefined))).toEqual(["B", "C", "A"]);
    expect(sameOrder(movedBefore([a, b, c], a, "B"), [a, b, c])).toBe(true);
  });

  it("reserves Unscheduled, which is no horizon at all", () => {
    expect(reservedHorizon(" unscheduled ")).toBe(true);
    expect(reservedHorizon("Someday")).toBe(false);
  });

  it("never anchors to a fallback, whose rank belongs to another scope", () => {
    const c = entry("C", GLOBAL_FALLBACK, "Next");
    const d = entry("D", UNSCHEDULED);
    expect(positionFor([c, d], "D")).toBeUndefined();
  });
});

describe("the placement a change writes", () => {
  const area = { kind: "area" as const, areaId: "AREA", descendants: false };

  it("edits an own placement under its revision, keeping what is not changed", () => {
    const m = placementChange(entry("A", EXACT, "Now", { pinned: true, revision: 4n }), area, { horizon: "Next" });
    expect(m.precondition).toEqual({ case: "expectedRevision", value: 4n });
    expect(m.horizon).toBe("Next");
    expect(m.pinned).toBe(true);
    expect(m.scope).toEqual({ scope: { case: "areaId", value: "AREA" } });
  });

  it("creates an override from the fallback it showed, so only the change differs", () => {
    const m = placementChange(entry("C", GLOBAL_FALLBACK, "Later", { pinned: true }), area, { pinned: false });
    expect(m.precondition).toEqual({ case: "createIfAbsent", value: {} });
    expect(m.horizon).toBe("Later");
    expect(m.pinned).toBe(false);
  });

  it("clears the horizon to unschedule, and places an unscheduled entry globally", () => {
    expect(placementChange(entry("A", EXACT, "Now"), area, { horizon: null }).horizon).toBeUndefined();
    const g = placementChange(entry("D", UNSCHEDULED), { kind: "global" }, { horizon: "Now" });
    expect(g.scope).toEqual({ scope: { case: "global", value: {} } });
    expect(g.horizon).toBe("Now");
    expect(g.precondition?.case).toBe("createIfAbsent");
  });
});

describe("reading sequencing", () => {
  it("says what precedes and what advances each subject", () => {
    const link = (kind: RelationKind, from: string, to: string) => ({
      kind: { case: "relation" as const, value: kind },
      from: { type: ResourceType.RECORD, id: from },
      to: { type: ResourceType.RECORD, id: to },
    });
    const of = sequencingOf({ entries: [], sequencing: [link(RelationKind.PRECEDES, "A", "B"), link(RelationKind.ADVANCES, "S", "B")].map((l) => l as never) });
    expect(of("B")).toEqual({ after: ["A"], before: [], approaches: ["S"], advances: [] });
    expect(of("A").before).toEqual(["B"]);
    expect(of("S").advances).toEqual(["B"]);
  });
});
