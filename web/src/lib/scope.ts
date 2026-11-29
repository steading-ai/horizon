import { create } from "@bufbuild/protobuf";

import { ScopeSchema, type Scope as ScopeMessage } from "../gen/horizon/v1/service_pb";
import { UnitSchema } from "../gen/horizon/v1/resources_pb";

// The scope, and what else a view shows, live in the URL, so reload, back,
// forward, and a copied link all land on the same view (docs/ux.md §2).

/** The search parameters every view shares. */
export interface ShellSearch {
  /** area is the selected area's ID. */
  area?: string;
  /** descendants includes the selected area's descendants. */
  descendants?: boolean;
  /** unassigned selects the records in no area. */
  unassigned?: boolean;
  /** record is the record open in the detail panel. */
  record?: string;
}

/** Scope is what a view is narrowed to. */
export type Scope =
  | { kind: "global" }
  | { kind: "unassigned" }
  | { kind: "area"; areaId: string; descendants: boolean };

const ulid = /^[0-9A-HJKMNP-TV-Z]{26}$/;

function flag(value: unknown): boolean | undefined {
  return value === true || value === "true" || value === "1" || value === 1 ? true : undefined;
}

function id(value: unknown): string | undefined {
  return typeof value === "string" && ulid.test(value) ? value : undefined;
}

/**
 * parseSearch reads the shared parameters from a URL's search, keeping only
 * what is well formed: an ID that is not a ULID, or a flag that is not
 * true, is left out rather than guessed at.
 */
export function parseSearch(raw: Record<string, unknown>): ShellSearch {
  const out: ShellSearch = {};
  const area = id(raw.area);
  if (area) {
    out.area = area;
    if (flag(raw.descendants)) out.descendants = true;
  } else if (flag(raw.unassigned)) {
    out.unassigned = true;
  }
  const record = id(raw.record);
  if (record) out.record = record;
  return out;
}

/** scopeOf is the scope the parameters select; global when none does. */
export function scopeOf(search: ShellSearch): Scope {
  if (search.area) return { kind: "area", areaId: search.area, descendants: search.descendants ?? false };
  if (search.unassigned) return { kind: "unassigned" };
  return { kind: "global" };
}

/** searchFor is the parameters that select a scope, keeping the rest. */
export function searchFor(scope: Scope, rest: ShellSearch = {}): ShellSearch {
  const out: ShellSearch = { ...rest };
  delete out.area;
  delete out.descendants;
  delete out.unassigned;
  switch (scope.kind) {
    case "area":
      out.area = scope.areaId;
      if (scope.descendants) out.descendants = true;
      break;
    case "unassigned":
      out.unassigned = true;
      break;
    case "global":
      break;
  }
  return out;
}

/** scopeParams is only the parameters that select the scope. */
export function scopeParams(search: ShellSearch): ShellSearch {
  return searchFor(scopeOf(search));
}

/** toScopeMessage is the scope as the contract's Scope. */
export function toScopeMessage(scope: Scope): ScopeMessage {
  switch (scope.kind) {
    case "area":
      return create(ScopeSchema, { scope: { case: "area", value: { areaId: scope.areaId, includeDescendants: scope.descendants } } });
    case "unassigned":
      return create(ScopeSchema, { scope: { case: "unassigned", value: create(UnitSchema) } });
    case "global":
      return create(ScopeSchema, { scope: { case: "global", value: create(UnitSchema) } });
  }
}
