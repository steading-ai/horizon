import {
  CommitmentState,
  InquiryState,
  InterestState,
  OutcomeState,
  PossibilityState,
  StrategyState,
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
