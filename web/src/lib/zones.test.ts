import { describe, expect, it } from "vitest";

import { instantOf, wallIn, wallOf } from "./zones";

describe("a wall-clock time in a zone", () => {
  it("is the instant it names there, offset made explicit", () => {
    expect(instantOf("2026-11-01T00:00", "UTC")?.toISOString()).toBe("2026-11-01T00:00:00.000Z");
    expect(instantOf("2026-11-01T00:00", "Europe/Berlin")?.toISOString()).toBe("2026-10-31T23:00:00.000Z");
    expect(instantOf("2026-07-01T00:00", "Europe/Berlin")?.toISOString()).toBe("2026-06-30T22:00:00.000Z");
    expect(instantOf("2026-11-01T09:30", "America/New_York")?.toISOString()).toBe("2026-11-01T14:30:00.000Z");
    expect(instantOf("not a time", "UTC")).toBeUndefined();
  });

  it("round-trips through UTC to the minute", () => {
    expect(wallOf(new Date("2026-01-01T10:00:00Z"))).toBe("2026-01-01T10:00");
  });
});

describe("a wall-clock time at a clock change", () => {
  it("is the earlier instant when it happens twice, and nothing when it never happens", () => {
    expect(instantOf("2026-10-25T02:30", "Europe/Berlin")?.toISOString()).toBe("2026-10-25T00:30:00.000Z");
    expect(instantOf("2026-11-01T01:30", "America/New_York")?.toISOString()).toBe("2026-11-01T05:30:00.000Z");
    expect(instantOf("2026-03-29T02:30", "Europe/Berlin")).toBeUndefined();
    expect(instantOf("2026-03-08T02:30", "America/New_York")).toBeUndefined();
  });

  it("reads back in another zone as the same instant", () => {
    const at = new Date("2026-11-01T00:00:00Z");
    expect(wallIn(at, "Europe/Berlin")).toBe("2026-11-01T01:00");
    expect(instantOf(wallIn(at, "Europe/Berlin"), "Europe/Berlin")?.toISOString()).toBe(at.toISOString());
  });
});
