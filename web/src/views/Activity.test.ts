import { describe, expect, it } from "vitest";

import { activitySearchOf, tagsOf } from "./Activity";

describe("the Activity filters in a URL", () => {
  it("read tags as a list, or as comma-separated text a person typed", () => {
    expect(activitySearchOf({ tag: ["a,b", "mode:explore"] }).tag).toEqual(["a,b", "mode:explore"]);
    expect(activitySearchOf({ tag: " mode:explore , mode:decide " }).tag).toEqual(["mode:explore", "mode:decide"]);
    expect(activitySearchOf({ tag: "" }).tag).toBeUndefined();
    expect(activitySearchOf({ tag: [1, ""] }).tag).toBeUndefined();
  });

  it("keep only well-formed dates and record IDs", () => {
    expect(activitySearchOf({ from: "2026-11-02", to: "Nov 3", subject: "01ARZ3NDEKTSV4RRFFQ69G5FAV" })).toEqual({ from: "2026-11-02", subject: "01ARZ3NDEKTSV4RRFFQ69G5FAV" });
    expect(activitySearchOf({ subject: "not-an-id" })).toEqual({});
  });

  it("split typed tags on commas, dropping blanks", () => {
    expect(tagsOf("a, b,,c ")).toEqual(["a", "b", "c"]);
    expect(tagsOf("")).toEqual([]);
  });
});
