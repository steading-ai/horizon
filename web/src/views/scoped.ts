import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery } from "@connectrpc/connect-query";

import { RecordKind } from "../gen/horizon/v1/resources_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import type { Record as RecordMessage } from "../gen/horizon/v1/resources_pb";
import { scopeOf, toScopeMessage, type Scope } from "../lib/scope";
import { useShellSearch } from "../shell/search";

export type KindName = "interest" | "inquiry" | "possibility" | "outcome" | "strategy" | "commitment";

const kindNumbers: Record<KindName, RecordKind> = {
  interest: RecordKind.INTEREST,
  inquiry: RecordKind.INQUIRY,
  possibility: RecordKind.POSSIBILITY,
  outcome: RecordKind.OUTCOME,
  strategy: RecordKind.STRATEGY,
  commitment: RecordKind.COMMITMENT,
};

/** pageSize is how many records a page lists before offering more. */
export const pageSize = 100;

export interface ScopedRecords {
  scope: Scope;
  records: RecordMessage[] | undefined;
  isPending: boolean;
  error: Error | null;
  /** scopeGone is true when the scope names an area the service does not hold. */
  scopeGone: boolean;
  hasMore: boolean;
  isFetchingMore: boolean;
  more: () => void;
}

/**
 * useScopedRecords lists the records of some kinds in the URL's scope, a
 * page at a time, with the route to the next page.
 */
export function useScopedRecords(kinds: KindName[] = [], size = pageSize): ScopedRecords {
  const search = useShellSearch();
  const scope = scopeOf(search);
  const q = useInfiniteQuery(
    HorizonService.method.listRecords,
    { scope: toScopeMessage(scope), kinds: kinds.map((k) => kindNumbers[k]), pageSize: size, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  return {
    scope,
    records: q.data?.pages.flatMap((p) => p.records),
    isPending: q.isPending,
    error: q.error,
    scopeGone: scope.kind === "area" && q.error !== null && ConnectError.from(q.error).code === Code.NotFound,
    hasMore: q.hasNextPage,
    isFetchingMore: q.isFetchingNextPage,
    more: () => void q.fetchNextPage(),
  };
}
