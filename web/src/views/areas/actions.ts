import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";

import type { AreaEntry } from "../../gen/horizon/v1/service_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";

/** Step is a move of one place among visible siblings. */
export type Step = "up" | "down";

/**
 * neighborOf is the visible sibling an area would cross moving one place,
 * if there is one: the move is stated against it, so the service sets the
 * order and the person never sees a rank.
 */
export function neighborOf(entry: AreaEntry, visible: readonly AreaEntry[], step: Step): AreaEntry | undefined {
  const siblings = visible.filter((e) => e.area?.parentId === entry.area?.parentId);
  const at = siblings.findIndex((e) => e.area?.id === entry.area?.id);
  return at < 0 ? undefined : siblings[step === "up" ? at - 1 : at + 1];
}

/** useReorder moves an area among its siblings, before or after one of them, and reports a refusal. */
export function useReorder(): { reorder: (entry: AreaEntry, position: { beforeId: string } | { afterId: string }) => Promise<Failure | null>; pending: boolean } {
  const queryClient = useQueryClient();
  const m = useMutation(HorizonService.method.reorderArea);
  const reorder = async (entry: AreaEntry, position: { beforeId: string } | { afterId: string }) => {
    const area = entry.area;
    if (!area) return null;
    try {
      await m.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: {
          areaId: area.id,
          expectedRevision: area.meta?.revision ?? 0n,
          position: { position: "beforeId" in position ? { case: "beforeId", value: position.beforeId } : { case: "afterId", value: position.afterId } },
        },
      });
      await queryClient.invalidateQueries();
      return null;
    } catch (err) {
      await queryClient.invalidateQueries();
      return failureOf(err);
    }
  };
  return { reorder, pending: m.isPending };
}

/** stepPosition states a one-place move against the neighbor it crosses. */
export function stepPosition(neighbor: AreaEntry, step: Step): { beforeId: string } | { afterId: string } {
  const id = neighbor.area?.id ?? "";
  return step === "up" ? { beforeId: id } : { afterId: id };
}
