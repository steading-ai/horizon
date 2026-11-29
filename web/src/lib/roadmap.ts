import type { MessageInitShape } from "@bufbuild/protobuf";

import { RelationKind } from "../gen/horizon/v1/resources_pb";
import type { SetPlanningPlacementMutationSchema, SiblingPositionSchema } from "../gen/horizon/v1/mutations_pb";
import { PlacementSource, type RoadmapEntry } from "../gen/horizon/v1/service_pb";
import type { Roadmap } from "./direction";
import type { Scope } from "./scope";

/**
 * A roadmap as the view lays it out: the entries the service ordered,
 * grouped by their horizon label. Now, Next, and Later come first because
 * they are the presentation defaults (docs/domain-model.md §9); any other
 * label follows in the order it first appears; entries with no horizon
 * are Unscheduled, last. Within a group, entries keep the service's order.
 */

export const defaultHorizons = ["Now", "Next", "Later"];

/** Group is one horizon's entries; horizon is absent for Unscheduled. */
export interface Group {
  label: string;
  horizon: string | undefined;
  entries: RoadmapEntry[];
}

/** horizonOf is the label an entry shows under; absent means unscheduled. */
export function horizonOf(e: RoadmapEntry): string | undefined {
  return e.source === PlacementSource.UNSCHEDULED ? undefined : e.placement?.horizon;
}

/** groupsOf lays a roadmap's entries out by horizon, always offering the defaults and Unscheduled. */
export function groupsOf(entries: RoadmapEntry[]): Group[] {
  const labels = [...defaultHorizons];
  for (const e of entries) {
    const h = horizonOf(e);
    if (h !== undefined && !labels.includes(h)) labels.push(h);
  }
  const groups: Group[] = labels.map((label) => ({ label, horizon: label, entries: [] }));
  const unscheduled: Group = { label: "Unscheduled", horizon: undefined, entries: [] };
  for (const e of entries) {
    const h = horizonOf(e);
    (h === undefined ? unscheduled : (groups.find((g) => g.horizon === h) ?? unscheduled)).entries.push(e);
  }
  return [...groups, unscheduled];
}

/** own reports whether an entry's placement belongs to the scope the roadmap shows. */
export function own(e: RoadmapEntry): boolean {
  return e.source === PlacementSource.EXACT && e.placement !== undefined;
}

type Position = MessageInitShape<typeof SiblingPositionSchema>;

/** pinnedOf is whether an entry shows as pinned in its view. */
export function pinnedOf(e: RoadmapEntry): boolean {
  return e.source !== PlacementSource.UNSCHEDULED && (e.placement?.pinned ?? false);
}

/**
 * positionFor says where a moved entry goes among the scope's own
 * placements, given the order its group should show: after the nearest
 * entry before it that has one, or else before the nearest after it. The
 * service lists pinned placements first whatever their rank, so only
 * entries pinned as it is can anchor it; and ranks of two scopes are never
 * compared, so neither can a fallback. With no anchor at all, the service
 * keeps or appends it.
 */
export function positionFor(order: RoadmapEntry[], movedId: string): Position | undefined {
  const at = order.findIndex((e) => e.subject?.id === movedId);
  const self = order[at];
  if (!self) return undefined;
  const anchor = (e: RoadmapEntry | undefined) => e !== undefined && own(e) && e.placement !== undefined && pinnedOf(e) === pinnedOf(self);
  for (let i = at - 1; i >= 0; i--) {
    const e = order[i];
    if (anchor(e) && e?.placement) return { position: { case: "afterId", value: e.placement.id } };
  }
  for (let i = at + 1; i < order.length; i++) {
    const e = order[i];
    if (anchor(e) && e?.placement) return { position: { case: "beforeId", value: e.placement.id } };
  }
  return undefined;
}

/**
 * movedBefore is a group's order with one entry taken out and put back
 * just before another, or at the end when there is none.
 */
export function movedBefore(order: RoadmapEntry[], entry: RoadmapEntry, beforeId: string | undefined): RoadmapEntry[] {
  const rest = order.filter((e) => e.subject?.id !== entry.subject?.id);
  const at = beforeId === undefined ? -1 : rest.findIndex((e) => e.subject?.id === beforeId);
  return at < 0 ? [...rest, entry] : [...rest.slice(0, at), entry, ...rest.slice(at)];
}

/** sameOrder reports whether two orders list the same subjects in the same order. */
export function sameOrder(a: RoadmapEntry[], b: RoadmapEntry[]): boolean {
  return a.length === b.length && a.every((e, i) => e.subject?.id === b[i]?.subject?.id);
}

/** reservedHorizon reports whether a label would read as Unscheduled, which is the absence of one. */
export function reservedHorizon(label: string): boolean {
  return label.trim().toLowerCase() === "unscheduled";
}

/** Change is what an arrangement alters: the horizon (null for unscheduled), the pin, or the position. */
export interface Change {
  horizon?: string | null;
  pinned?: boolean;
  position?: Position | undefined;
}

type PlacementMutation = MessageInitShape<typeof SetPlanningPlacementMutationSchema>;

/**
 * placementChange is the SetPlanningPlacement that arranges an entry in a
 * scope. An entry with its own placement there is edited under its
 * revision; any other gets one created, starting from what it showed (the
 * global fallback's horizon and pin), so only the asked-for change differs.
 */
export function placementChange(e: RoadmapEntry, scope: Scope, change: Change): PlacementMutation {
  const current = e.source === PlacementSource.UNSCHEDULED ? undefined : e.placement;
  const horizon = change.horizon === null ? undefined : (change.horizon ?? current?.horizon);
  return {
    subjectId: e.subject?.id ?? "",
    scope: scope.kind === "area" ? { scope: { case: "areaId", value: scope.areaId } } : { scope: { case: "global", value: {} } },
    precondition:
      own(e) && e.placement
        ? { case: "expectedRevision", value: e.placement.meta?.revision ?? 0n }
        : { case: "createIfAbsent", value: {} },
    ...(horizon !== undefined ? { horizon } : {}),
    pinned: change.pinned ?? current?.pinned ?? false,
    ...(change.position ? { position: change.position } : {}),
  };
}

/** Sequencing is what the roadmap's links say about one subject, all advisory. */
export interface Sequencing {
  /** after are the subjects that precede it. */
  after: string[];
  /** before are the subjects it precedes. */
  before: string[];
  /** approaches are the strategies or outcomes that advance it. */
  approaches: string[];
  /** advances are the outcomes it advances. */
  advances: string[];
}

/** sequencingOf reads the roadmap's precedes and advances links for each subject. */
export function sequencingOf(roadmap: Roadmap): (id: string) => Sequencing {
  const by = new Map<string, Sequencing>();
  const get = (id: string) => {
    let s = by.get(id);
    if (!s) {
      s = { after: [], before: [], approaches: [], advances: [] };
      by.set(id, s);
    }
    return s;
  };
  for (const l of roadmap.sequencing) {
    if (l.kind.case !== "relation" || !l.from || !l.to) continue;
    if (l.kind.value === RelationKind.PRECEDES) {
      get(l.from.id).before.push(l.to.id);
      get(l.to.id).after.push(l.from.id);
    } else if (l.kind.value === RelationKind.ADVANCES) {
      get(l.from.id).advances.push(l.to.id);
      get(l.to.id).approaches.push(l.from.id);
    }
  }
  return (id) => by.get(id) ?? { after: [], before: [], approaches: [], advances: [] };
}
