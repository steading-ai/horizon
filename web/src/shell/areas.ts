import { useInfiniteQuery } from "@connectrpc/connect-query";
import { useEffect } from "react";

import { ArchiveFilter, HorizonService, type AreaEntry } from "../gen/horizon/v1/service_pb";

/**
 * useAreas is every area, in tree order, read a page at a time until the
 * list is complete: the tree is only right whole, since a child listed
 * without its parent would read as a root. Archived areas are left out
 * unless asked for.
 */
export function useAreas(opts: { archived?: boolean } = {}): { entries: AreaEntry[] | undefined; isPending: boolean; complete: boolean } {
  const q = useInfiniteQuery(
    HorizonService.method.listAreas,
    { archive: opts.archived ? ArchiveFilter.INCLUDE : ArchiveFilter.EXCLUDE, pageSize: 200, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);
  return {
    entries: q.data?.pages.flatMap((p) => p.areas),
    isPending: q.isPending,
    complete: q.data !== undefined && !hasNextPage,
  };
}
