import { describe, expect, it } from "vitest";

import { parseSearch, scopeOf, searchFor, toScopeMessage } from "./scope";

const area = "01JDW4Z9X8Y7W6V5T4S3R2Q1P0";

describe("the scope in the URL", () => {
  it("is global when nothing selects another", () => {
    expect(scopeOf(parseSearch({}))).toEqual({ kind: "global" });
  });

  it("reads an area with its descendants, and survives a round trip", () => {
    const search = parseSearch({ area, descendants: "true", record: area });
    expect(scopeOf(search)).toEqual({ kind: "area", areaId: area, descendants: true });
    expect(parseSearch({ ...searchFor(scopeOf(search), search) })).toEqual(search);
  });

  it("drops what is malformed rather than guessing", () => {
    expect(parseSearch({ area: "not-an-id", descendants: "true", record: "x" })).toEqual({});
    expect(parseSearch({ descendants: "true" })).toEqual({});
  });

  it("prefers an area to unassigned, and keeps other parameters when the scope changes", () => {
    expect(scopeOf(parseSearch({ area, unassigned: "1" })).kind).toBe("area");
    expect(searchFor({ kind: "unassigned" }, { area, descendants: true, record: area })).toEqual({ unassigned: true, record: area });
  });

  it("becomes the contract's Scope", () => {
    expect(toScopeMessage({ kind: "area", areaId: area, descendants: true }).scope).toMatchObject({
      case: "area",
      value: { areaId: area, includeDescendants: true },
    });
    expect(toScopeMessage({ kind: "unassigned" }).scope.case).toBe("unassigned");
    expect(toScopeMessage({ kind: "global" }).scope.case).toBe("global");
  });
});
