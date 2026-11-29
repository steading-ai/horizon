import { RelationKind, ResourceType } from "../gen/horizon/v1/resources_pb";
import type { RelationRule } from "../gen/horizon/v1/service_pb";

/**
 * An endpoint as the advertised relation rules name it: a resource type,
 * and for a record its kind too (GetCapabilities, RelationRule).
 */
export interface Endpoint {
  type: "record" | "contribution" | "assessment" | "reference";
  /** kind is a record's kind, such as "outcome"; absent for another type. */
  kind?: string;
}

/** fits reports whether an endpoint is one a rule's side names. */
function fits(names: string[], e: Endpoint): boolean {
  return names.some((n) => n === e.type || (e.type === "record" && e.kind !== undefined && n === e.kind));
}

/** allowedKinds are the relation kinds the server accepts from source to target, in rule order. */
export function allowedKinds(rules: RelationRule[], source: Endpoint, target: Endpoint): RelationKind[] {
  return rules
    .filter((r) => fits(r.sources, source) && fits(r.targets, target))
    .filter((r) => !r.sameKind || (source.type === "record" && target.type === "record" && source.kind === target.kind))
    .map((r) => r.kind);
}

/** How each kind reads from the record shown: what it does, and what is done to it. */
export const phrases: Record<RelationKind, { out: string; in: string }> = {
  [RelationKind.UNSPECIFIED]: { out: "", in: "" },
  [RelationKind.RELATES_TO]: { out: "Related to", in: "Related to" },
  [RelationKind.INFORMS]: { out: "Informs", in: "Informed by" },
  [RelationKind.INSPIRES]: { out: "Inspires", in: "Inspired by" },
  [RelationKind.SUPPORTS]: { out: "Supports", in: "Supported by" },
  [RelationKind.CHALLENGES]: { out: "Challenges", in: "Challenged by" },
  [RelationKind.ADVANCES]: { out: "Advances", in: "Advanced by" },
  [RelationKind.SUPERSEDES]: { out: "Supersedes", in: "Superseded by" },
  [RelationKind.PRECEDES]: { out: "Comes before (advisory)", in: "Comes after (advisory)" },
};

/** endpointType is a resource type as the rules name it, if relations may use it. */
export function endpointType(t: ResourceType): Endpoint["type"] | undefined {
  switch (t) {
    case ResourceType.RECORD:
      return "record";
    case ResourceType.CONTRIBUTION:
      return "contribution";
    case ResourceType.ASSESSMENT:
      return "assessment";
    case ResourceType.REFERENCE:
      return "reference";
    default:
      return undefined;
  }
}
