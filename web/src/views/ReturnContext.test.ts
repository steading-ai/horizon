import { describe, expect, it } from "vitest";

import { sinceOf } from "./ReturnContext";

describe("a since date from the URL", () => {
  it("is a calendar date that exists, or nothing", () => {
    expect(sinceOf({ since: "2026-11-01" })).toBe("2026-11-01");
    expect(sinceOf({ since: "2028-02-29" })).toBe("2028-02-29");
    expect(sinceOf({ since: "2026-02-31" })).toBeUndefined();
    expect(sinceOf({ since: "2026-13-01" })).toBeUndefined();
    expect(sinceOf({ since: "yesterday" })).toBeUndefined();
    expect(sinceOf({ since: 20261101 })).toBeUndefined();
    expect(sinceOf({})).toBeUndefined();
  });
});
