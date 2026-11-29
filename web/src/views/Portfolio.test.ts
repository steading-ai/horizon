import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { PeriodSchema } from "../gen/horizon/v1/resources_pb";
import { amountText, periodText, portfolioSearchOf } from "./Portfolio";

describe("an amount as shown", () => {
  it("groups the whole part and keeps the fraction exactly as stored", () => {
    expect(amountText("3000000")).toBe("3,000,000");
    expect(amountText("0.10")).toBe("0.10");
    expect(amountText("1234.5000")).toBe("1,234.5000");
    expect(amountText("30")).toBe("30");
    expect(amountText("0070000")).toBe("0070000");
  });
});

describe("a period as shown", () => {
  const at = (d: string) => timestampFromDate(new Date(`${d}T00:00:00Z`));
  it("is UTC dates with the end exclusive, open-ended, or the unspecified period", () => {
    expect(periodText(undefined)).toBe("Unspecified period");
    expect(periodText(create(PeriodSchema, {}))).toBe("Unspecified period");
    expect(periodText(create(PeriodSchema, { start: at("2026-11-01"), end: at("2026-12-01") }))).toBe("2026-11-01 to before 2026-12-01 (UTC)");
    expect(periodText(create(PeriodSchema, { start: at("2026-11-01") }))).toBe("from 2026-11-01 (UTC), open-ended");
    const instant = (iso: string) => timestampFromDate(new Date(iso));
    expect(periodText(create(PeriodSchema, { start: instant("2026-01-01T10:00:00Z"), end: instant("2026-01-01T20:00:00Z") }))).toBe(
      "2026-01-01 10:00 to before 2026-01-01 20:00 (UTC)",
    );
    expect(periodText(create(PeriodSchema, { start: instant("2025-12-31T23:00:00Z"), end: instant("2026-01-31T23:00:30Z") }))).toBe(
      "2025-12-31 23:00 to before 2026-01-31 23:00:30 (UTC)",
    );
  });
});

describe("the portfolio's state filter", () => {
  it("keeps only known states", () => {
    expect(portfolioSearchOf({ states: ["paused", "nonsense", 3] })).toEqual({ states: ["paused"] });
    expect(portfolioSearchOf({})).toEqual({});
  });
});
