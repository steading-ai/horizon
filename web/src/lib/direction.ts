import {
  CommitmentState,
  OutcomeState,
  RelationKind,
  StrategyState,
  type Assessment,
  type Decision,
  type Link,
  type Record as RecordMessage,
} from "../gen/horizon/v1/resources_pb";
import { ContextSection, type GetContextResponse, type RoadmapEntry } from "../gen/horizon/v1/service_pb";

/**
 * The overview's sections, arranged only from what the service ordered:
 * the roadmap's effective order (pins, then placements by rank, then
 * unscheduled subjects oldest first) and, for what the roadmap does not
 * hold, each context section's own order. Nothing here scores importance
 * (docs/ux.md §4).
 */

/** Allocated is a commitment toward an outcome, and the ID of the record that advances it which the commitment goes through, if any. */
export interface Allocated {
  commitment: RecordMessage;
  via?: string | undefined;
}

/** Roadmap is a scope's whole roadmap: every page's entries and sequencing links. */
export interface Roadmap {
  entries: RoadmapEntry[];
  sequencing: Link[];
}

export interface Direction {
  /** pinned are the pinned outcomes and strategies that are still current, in roadmap order. */
  pinned: RecordMessage[];
  /** pursuing are the pursuing outcomes not pinned. */
  pursuing: RecordMessage[];
  /** considered are the proposed and paused outcomes not pinned. */
  considered: RecordMessage[];
  /** strategies are the selected strategies not pinned. */
  strategies: RecordMessage[];
  /** active and paused are the commitments in those states, never a proposed one. */
  active: RecordMessage[];
  paused: RecordMessage[];
  decisions: Decision[];
  inquiries: RecordMessage[];
  possibilities: RecordMessage[];
  /** assessment is an outcome's latest assessment, if it has one. */
  assessment: (outcomeId: string) => Assessment | undefined;
  /** allocations are the commitments toward an outcome: aimed at it, or at a strategy or outcome that advances it. */
  allocations: (outcomeId: string) => Allocated[];
  /** advances are the outcomes a strategy or outcome advances, by ID. */
  advances: (strategyId: string) => string[];
  /** record is a record the context or roadmap holds, by ID. */
  record: (id: string) => RecordMessage | undefined;
  /** omitted counts what each section's budget left out. */
  omitted: Partial<Record<ContextSection, number>>;
}

function section(ctx: GetContextResponse, which: ContextSection) {
  return ctx.sections.find((s) => s.section === which);
}

function recordsOf(ctx: GetContextResponse, which: ContextSection): RecordMessage[] {
  return (section(ctx, which)?.items ?? []).flatMap((i) => (i.resource?.resource.case === "record" ? [i.resource.resource.value] : []));
}

function outcomeState(r: RecordMessage): OutcomeState | undefined {
  return r.payload.case === "outcome" ? r.payload.value.state : undefined;
}

function strategyState(r: RecordMessage): StrategyState | undefined {
  return r.payload.case === "strategy" ? r.payload.value.state : undefined;
}

function commitmentState(r: RecordMessage): CommitmentState | undefined {
  return r.payload.case === "commitment" ? r.payload.value.state : undefined;
}

/** current reports whether a roadmap subject is still part of the direction. */
function current(r: RecordMessage): boolean {
  if (r.archived) return false;
  const o = outcomeState(r);
  if (o !== undefined) return o === OutcomeState.PROPOSED || o === OutcomeState.PURSUING || o === OutcomeState.PAUSED;
  const s = strategyState(r);
  return s === StrategyState.PROPOSED || s === StrategyState.SELECTED;
}

/**
 * arrange lays out the overview from one context read and a roadmap. The
 * roadmap is the scope's own, or, for a scope that has none (unassigned),
 * the global one: that orders and relates its records, but its pins belong
 * to another scope, so pinned stays empty.
 */
export function arrange(ctx: GetContextResponse, roadmap: Roadmap | undefined, ownRoadmap = true): Direction {
  const entries = roadmap?.entries ?? [];
  const position = new Map<string, number>();
  entries.forEach((e, i) => {
    if (e.subject) position.set(e.subject.id, i);
  });
  // Records the roadmap does not order keep their context order, after
  // every record it does.
  const ordered = (rs: RecordMessage[]) =>
    rs
      .map((r, i) => ({ r, key: position.get(r.id) ?? entries.length + i }))
      .sort((a, b) => a.key - b.key)
      .map((x) => x.r);

  const pinnedIds = new Set(
    entries.filter((e) => ownRoadmap && e.placement?.pinned && e.subject && current(e.subject)).map((e) => e.subject?.id ?? ""),
  );
  const pinned = entries.flatMap((e) => (e.subject && pinnedIds.has(e.subject.id) ? [e.subject] : []));
  const unpinned = (rs: RecordMessage[]) => rs.filter((r) => !pinnedIds.has(r.id));

  const outcomes = ordered(recordsOf(ctx, ContextSection.OUTCOMES));
  const strategies = ordered(recordsOf(ctx, ContextSection.STRATEGIES));
  // The context holds only active and paused commitments; a proposed one
  // is not an investment, so it is kept out here too.
  const commitments = recordsOf(ctx, ContextSection.COMMITMENTS).filter((c) => {
    const st = commitmentState(c);
    return st === CommitmentState.ACTIVE || st === CommitmentState.PAUSED;
  });

  const byId = new Map<string, RecordMessage>();
  for (const e of entries) if (e.subject) byId.set(e.subject.id, e.subject);
  for (const s of ctx.sections) {
    for (const i of s.items) if (i.resource?.resource.case === "record") byId.set(i.resource.resource.value.id, i.resource.resource.value);
  }

  const advancing = new Map<string, string[]>();
  for (const l of roadmap?.sequencing ?? []) {
    if (l.kind.case !== "relation" || l.kind.value !== RelationKind.ADVANCES || !l.from || !l.to) continue;
    advancing.set(l.from.id, [...(advancing.get(l.from.id) ?? []), l.to.id]);
  }

  const assessments = new Map<string, Assessment>();
  for (const i of section(ctx, ContextSection.ASSESSMENTS)?.items ?? []) {
    if (i.resource?.resource.case === "assessment") assessments.set(i.resource.resource.value.outcomeId, i.resource.resource.value);
  }

  const toward = (outcomeId: string): Allocated[] =>
    commitments.flatMap((c): Allocated[] => {
      if (c.payload.case !== "commitment") return [];
      const target = c.payload.value.targetId;
      if (target === outcomeId) return [{ commitment: c }];
      // advances runs from a strategy or an outcome toward an outcome; a
      // commitment to either goes toward the outcome it advances, wherever
      // that record's own areas are (docs/domain-model.md §4 and §8).
      if (advancing.get(target)?.includes(outcomeId)) return [{ commitment: c, via: target }];
      return [];
    });

  const omitted: Partial<Record<ContextSection, number>> = {};
  for (const s of ctx.sections) if (s.omitted > 0) omitted[s.section] = s.omitted;

  return {
    pinned,
    pursuing: unpinned(outcomes.filter((o) => outcomeState(o) === OutcomeState.PURSUING)),
    considered: unpinned(outcomes.filter((o) => outcomeState(o) !== OutcomeState.PURSUING)),
    strategies: unpinned(strategies.filter((s) => strategyState(s) === StrategyState.SELECTED)),
    active: commitments.filter((c) => commitmentState(c) === CommitmentState.ACTIVE),
    paused: commitments.filter((c) => commitmentState(c) === CommitmentState.PAUSED),
    decisions: (section(ctx, ContextSection.DECISIONS)?.items ?? []).flatMap((i) =>
      i.resource?.resource.case === "decision" ? [i.resource.resource.value] : [],
    ),
    inquiries: recordsOf(ctx, ContextSection.INQUIRIES),
    possibilities: recordsOf(ctx, ContextSection.POSSIBILITIES),
    assessment: (id) => assessments.get(id),
    allocations: toward,
    advances: (id) => advancing.get(id) ?? [],
    record: (id) => byId.get(id),
    omitted,
  };
}
