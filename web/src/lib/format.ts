import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { ComparisonOperator, RecordKind, type Criterion, type Record as RecordMessage } from "../gen/horizon/v1/resources_pb";
import { stateNames } from "./states";

const thisYear = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZoneName: "short" });
const otherYear = new Intl.DateTimeFormat(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZoneName: "short" });

/**
 * when is a timestamp as a person reads it: compact, with its zone named,
 * and with its year when that is not this one.
 */
export function when(ts: Timestamp | undefined, now: Date = new Date()): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  return (d.getFullYear() === now.getFullYear() ? thisYear : otherYear).format(d);
}

/** isoOf is a timestamp in ISO 8601, for a time element's datetime. */
export function isoOf(ts: Timestamp | undefined): string {
  return ts ? timestampDate(ts).toISOString() : "";
}

/** enumName is an enum value's short name: OUTCOME is outcome. */
export function enumName(e: Record<number, string>, value: number): string {
  const name = e[value];
  return name ? name.toLowerCase().replaceAll("_", " ") : "";
}

/** kindOf is a record's kind, by its short name. */
export function kindOf(r: RecordMessage): string {
  return enumName(RecordKind, r.kind);
}

/** stateOf is a record's payload state, by its short name. */
export function stateOf(r: RecordMessage): string {
  const p = r.payload;
  if (p.case === undefined) return "";
  return stateNames[p.case]?.[p.value.state]?.replaceAll("_", " ") ?? "";
}

/** isDemo reports whether a resource is fictional demo content (ADR-009). */
export function isDemo(keys: { namespace: string }[]): boolean {
  return keys.some((k) => k.namespace.startsWith("horizon.demo."));
}

const operatorWords: Partial<Record<ComparisonOperator, string>> = {
  [ComparisonOperator.LT]: "less than",
  [ComparisonOperator.LTE]: "at most",
  [ComparisonOperator.EQ]: "exactly",
  [ComparisonOperator.GTE]: "at least",
  [ComparisonOperator.GT]: "more than",
};

/** operatorText is a comparison as words: GTE is "at least". */
export function operatorText(op: ComparisonOperator): string {
  return operatorWords[op] ?? "";
}

/** targetText is a criterion's numeric target as words, such as "at least 10 users"; empty without one. */
export function targetText(c: Pick<Criterion, "target" | "unit">): string {
  if (!c.target) return "";
  return `${operatorText(c.target.operator)} ${c.target.decimalValue}${c.unit ? ` ${c.unit}` : ""}`;
}
