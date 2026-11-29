import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import {
  CommitmentState,
  InquiryState,
  InterestState,
  OutcomeState,
  PossibilityState,
  RecordKind,
  StrategyState,
  type Record as RecordMessage,
} from "../gen/horizon/v1/resources_pb";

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
  const value = p.value as { state: number; $typeName: string };
  return stateNames[p.case]?.[value.state]?.toLowerCase().replaceAll("_", " ") ?? "";
}

const stateNames: Partial<Record<string, Record<number, string>>> = {
  interest: InterestState,
  inquiry: InquiryState,
  possibility: PossibilityState,
  outcome: OutcomeState,
  strategy: StrategyState,
  commitment: CommitmentState,
};

/** isDemo reports whether a resource is fictional demo content (ADR-009). */
export function isDemo(keys: { namespace: string }[]): boolean {
  return keys.some((k) => k.namespace.startsWith("horizon.demo."));
}
