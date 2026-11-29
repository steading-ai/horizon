import { create } from "@bufbuild/protobuf";

import {
  CommitmentState,
  InquiryState,
  InterestState,
  OutcomeState,
  PossibilityState,
  RecordStateSchema,
  StrategyState,
  type RecordState,
} from "../gen/horizon/v1/resources_pb";

const names = (e: Record<string, string | number>): Record<number, string> => {
  const out: Record<number, string> = {};
  for (const [k, v] of Object.entries(e)) {
    if (typeof v === "number") out[v] = k.toLowerCase();
  }
  return out;
};

/** stateNames maps each kind's state numbers to their short names. */
export const stateNames: Partial<Record<string, Record<number, string>>> = {
  interest: names(InterestState),
  inquiry: names(InquiryState),
  possibility: names(PossibilityState),
  outcome: names(OutcomeState),
  strategy: names(StrategyState),
  commitment: names(CommitmentState),
};

/** StateOption is one state a kind of record can be in, by name and as the contract carries it. */
export interface StateOption {
  name: string;
  state: RecordState;
}

/** stateOptions are every state a kind of record can be in, in the enum's order. */
export function stateOptions(kind: string): StateOption[] {
  const of = <E extends number>(values: E[], make: (v: E) => RecordState) => values.map((v) => ({ name: stateNames[kind]?.[v] ?? String(v), state: make(v) }));
  switch (kind) {
    case "interest":
      return of(
        Object.values(InterestState).filter((v): v is InterestState => typeof v === "number" && v !== InterestState.UNSPECIFIED),
        (v) => create(RecordStateSchema, { state: { case: "interest", value: v } }));
    case "inquiry":
      return of(
        Object.values(InquiryState).filter((v): v is InquiryState => typeof v === "number" && v !== InquiryState.UNSPECIFIED),
        (v) => create(RecordStateSchema, { state: { case: "inquiry", value: v } }));
    case "possibility":
      return of(
        Object.values(PossibilityState).filter((v): v is PossibilityState => typeof v === "number" && v !== PossibilityState.UNSPECIFIED),
        (v) => create(RecordStateSchema, { state: { case: "possibility", value: v } }));
    case "outcome":
      return of(
        Object.values(OutcomeState).filter((v): v is OutcomeState => typeof v === "number" && v !== OutcomeState.UNSPECIFIED),
        (v) => create(RecordStateSchema, { state: { case: "outcome", value: v } }));
    case "strategy":
      return of(
        Object.values(StrategyState).filter((v): v is StrategyState => typeof v === "number" && v !== StrategyState.UNSPECIFIED),
        (v) => create(RecordStateSchema, { state: { case: "strategy", value: v } }));
    case "commitment":
      return of(
        Object.values(CommitmentState).filter((v): v is CommitmentState => typeof v === "number" && v !== CommitmentState.UNSPECIFIED),
        (v) => create(RecordStateSchema, { state: { case: "commitment", value: v } }));
    default:
      return [];
  }
}
