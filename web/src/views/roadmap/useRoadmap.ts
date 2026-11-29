import { skipToken, useInfiniteQuery } from "@connectrpc/connect-query";
import { useEffect, useMemo } from "react";

import { HorizonService } from "../../gen/horizon/v1/service_pb";
import type { Roadmap } from "../../lib/direction";
import { toScopeMessage, type Scope } from "../../lib/scope";

/**
 * useWholeRoadmap reads a scope's roadmap to its last page, since its order,
 * pins, and advances links are only right whole. The unassigned scope has
 * no roadmap; the global one still orders and relates its records.
 */
export function useWholeRoadmap(scope: Scope, pageSize: number | undefined, enabled: boolean): { data: Roadmap | undefined; isError: boolean; error: Error | null; isPending: boolean } {
  const q = useInfiniteQuery(
    HorizonService.method.getRoadmap,
    pageSize === undefined || !enabled ? skipToken : { scope: toScopeMessage(scope.kind === "unassigned" ? { kind: "global" } : scope), pageSize, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isError } = q;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage]);
  const pages = q.data?.pages;
  const data = useMemo(
    () => (pages && !hasNextPage ? { entries: pages.flatMap((p) => p.entries), sequencing: pages.flatMap((p) => p.sequencing) } : undefined),
    [pages, hasNextPage],
  );
  return { data, isError, error: q.error, isPending: q.isPending && pageSize !== undefined && enabled };
}

