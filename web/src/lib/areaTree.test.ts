import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { AreaEntrySchema } from "../gen/horizon/v1/service_pb";
import { ancestorsOrSelf, descendantsOf, moved, parentsOf, pathLabel, rehomeTargets, siblingsOf } from "./areaTree";

// Steading > Community, Steading > Writing > Drafts; Household alone.
const entries = [
  ["steading", undefined],
  ["community", "steading"],
  ["writing", "steading"],
  ["drafts", "writing"],
  ["household", undefined],
].map(([id, parentId]) => create(AreaEntrySchema, { area: { id, name: id, ...(parentId ? { parentId } : {}) } }));
const order = entries.map((e) => e.area?.id ?? "");

describe("the area tree", () => {
  const parents = parentsOf(entries);

  it("walks ancestors nearest first, and descendants however deep", () => {
    expect(ancestorsOrSelf("drafts", parents)).toEqual(["drafts", "writing", "steading"]);
    expect([...descendantsOf("steading", parents)].sort()).toEqual(["community", "drafts", "writing"]);
    expect(descendantsOf("household", parents).size).toBe(0);
  });

  it("sees a move before it applies", () => {
    const after = moved(parents, "writing", "household");
    expect(ancestorsOrSelf("drafts", after)).toEqual(["drafts", "writing", "household"]);
    expect(ancestorsOrSelf("drafts", parents)).toContain("steading");
  });

  it("stops at a cycle instead of looping", () => {
    const looped = moved(parents, "steading", "drafts");
    expect(ancestorsOrSelf("writing", looped)).toEqual(["writing", "steading", "drafts"]);
  });

  it("offers the global roadmap and the areas a subject would be in, never the one it leaves", () => {
    const after = moved(parents, "writing", "household");
    expect(rehomeTargets(["drafts"], after, order, "steading")).toEqual([
      { kind: "global" },
      { kind: "area", areaId: "writing" },
      { kind: "area", areaId: "drafts" },
      { kind: "area", areaId: "household" },
    ]);
    expect(rehomeTargets([], parents, order, "community")).toEqual([{ kind: "global" }]);
  });

  it("names an area by its path, so namesakes stay apart", () => {
    expect(pathLabel("drafts", entries)).toBe("steading / writing / drafts");
    expect(pathLabel("household", entries)).toBe("household");
  });

  it("names an area's siblings in their order", () => {
    expect(siblingsOf("writing", entries)).toEqual(["community", "writing"]);
    expect(siblingsOf("household", entries)).toEqual(["steading", "household"]);
  });
});
