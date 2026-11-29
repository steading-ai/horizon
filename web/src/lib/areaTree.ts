import type { AreaEntry } from "../gen/horizon/v1/service_pb";

/** Parents maps each area to its parent; a root area maps to undefined. */
export type Parents = ReadonlyMap<string, string | undefined>;

/** parentsOf is the tree's parentage, as the list states it. */
export function parentsOf(entries: readonly AreaEntry[]): Parents {
  const out = new Map<string, string | undefined>();
  for (const e of entries) if (e.area) out.set(e.area.id, e.area.parentId);
  return out;
}

/** moved is the parentage after one area moves under a new parent, or to the root. */
export function moved(parents: Parents, areaId: string, parentId: string | undefined): Parents {
  const out = new Map(parents);
  out.set(areaId, parentId);
  return out;
}

/**
 * ancestorsOrSelf are an area and its ancestors, nearest first. A cycle,
 * which the service never stores, ends the walk rather than looping.
 */
export function ancestorsOrSelf(areaId: string, parents: Parents): string[] {
  const out: string[] = [];
  for (let at: string | undefined = areaId; at !== undefined && !out.includes(at); at = parents.get(at)) out.push(at);
  return out;
}

/** descendantsOf are every area beneath one, however deep. */
export function descendantsOf(areaId: string, parents: Parents): Set<string> {
  const out = new Set<string>();
  for (const id of parents.keys()) {
    if (id !== areaId && ancestorsOrSelf(id, parents).includes(areaId)) out.add(id);
  }
  return out;
}

/** PlacementTarget is a roadmap a placement can live on: global, or one area's. */
export type PlacementTarget = { kind: "global" } | { kind: "area"; areaId: string };

/**
 * rehomeTargets are the roadmaps a stranded placement could move to once a
 * change applies: the global one, and each area the subject would then
 * belong to, directly or through a descendant, as docs/domain-model.md §9
 * judges an area placement. The roadmap it is stranded from is not one.
 * Areas come in the tree's order.
 */
export function rehomeTargets(subjectAreas: readonly string[], parents: Parents, order: readonly string[], strandedFrom: string | undefined): PlacementTarget[] {
  const valid = new Set(subjectAreas.flatMap((a) => ancestorsOrSelf(a, parents)));
  const areas = order.filter((id) => valid.has(id) && id !== strandedFrom).map((areaId): PlacementTarget => ({ kind: "area", areaId }));
  return [{ kind: "global" }, ...areas];
}

/** siblingsOf are the areas sharing a parent with one, in the list's order, the area itself included. */
export function siblingsOf(areaId: string, entries: readonly AreaEntry[]): string[] {
  const parent = entries.find((e) => e.area?.id === areaId)?.area?.parentId;
  return entries.filter((e) => e.area && e.area.parentId === parent).map((e) => e.area?.id ?? "");
}

/**
 * pathLabel names an area by its path from the top, "Home / Kitchen", so
 * two areas of one name stay apart wherever a list cannot show nesting.
 */
export function pathLabel(areaId: string, entries: readonly AreaEntry[]): string {
  const names = new Map(entries.flatMap((e) => (e.area ? [[e.area.id, e.area.name] as const] : [])));
  return ancestorsOrSelf(areaId, parentsOf(entries))
    .reverse()
    .map((id) => names.get(id) ?? "an area")
    .join(" / ");
}
