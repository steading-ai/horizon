import { create } from "@bufbuild/protobuf";
import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";

import { Loading } from "../components/RecordTable";
import {
  Direction,
  HorizonService,
} from "../gen/horizon/v1/service_pb";
import {
  InquiryState,
  InterestState,
  PossibilityState,
  RecordStateSchema,
  ResourceType,
  type Contribution,
  type Record as RecordMessage,
  type RecordState,
} from "../gen/horizon/v1/resources_pb";
import { failureOf, type Failure } from "../lib/errors";
import { isDemo, isoOf, kindOf, stateOf, when } from "../lib/format";
import { scopeOf, scopeParams, toScopeMessage } from "../lib/scope";
import { announce } from "../shell/announce";
import { useAreas } from "../shell/areas";
import { useShellSearch } from "../shell/search";
import { AddRelation } from "./record/Relations";
import { adoptedState, TransitionDialog } from "./record/StateActions";
import { contributionKindName, useFormToggle } from "./record/support";
import { RecordList } from "./RecordList";
import { useScopedRecords } from "./scoped";

/** ExplorationTabs moves between the lists of ideas and the Activity over contributions. */
export function ExplorationTabs({ current }: { current: "ideas" | "activity" }) {
  const search = useShellSearch();
  return (
    <nav className="tabs" aria-label="Exploration">
      <Link to="/exploration" search={scopeParams(search)} activeOptions={{ exact: true, includeSearch: false }} aria-current={current === "ideas" ? "page" : undefined}>
        Interests and possibilities
      </Link>
      <Link to="/exploration/activity" search={scopeParams(search)} aria-current={current === "activity" ? "page" : undefined}>
        Activity
      </Link>
    </nav>
  );
}

/** Recent is what has been contributed to a record: how many, and the latest. */
export interface Recent {
  count: number;
  latest: Contribution | undefined;
}

/** Recents is each record's recent contributions, once every page has been read. */
export interface Recents {
  get: (recordId: string) => Recent | undefined;
  /** complete is true once every page is read; until then no count is claimed. */
  complete: boolean;
  failed: boolean;
}

/**
 * useRecentContributions reads every current contribution in the scope,
 * page by page, and keeps each record's count and latest one, in the
 * service's recorded order. The contract offers no count, so this reads
 * them; at a person's scale that is a few pages.
 */
export function useRecentContributions(): Recents {
  const search = useShellSearch();
  const scope = scopeOf(search);
  const q = useInfiniteQuery(
    HorizonService.method.listContributions,
    { scope: toScopeMessage(scope), pageSize: 200, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);
  const pages = q.data?.pages;
  const by = useMemo(() => {
    const m = new Map<string, Recent>();
    for (const c of pages?.flatMap((p) => p.contributions) ?? []) {
      const r = m.get(c.recordId) ?? { count: 0, latest: undefined };
      m.set(c.recordId, { count: r.count + 1, latest: c });
    }
    return m;
  }, [pages]);
  return { get: (id) => by.get(id), complete: pages !== undefined && !hasNextPage, failed: q.isError };
}

/** RecentText says what has been contributed to a record, or that it is still being read, never a guess. */
export function RecentText({ recents, id }: { recents: Recents; id: string }) {
  if (recents.failed) return <>Contributions could not be read</>;
  if (!recents.complete) return <>Reading contributions…</>;
  const r = recents.get(id);
  if (!r?.latest) return <>Nothing contributed yet</>;
  return (
    <>
      {r.count === 1 ? "1 current contribution" : `${String(r.count)} current contributions`}, the latest a {contributionKindName(r.latest.kind)}{" "}
      <time dateTime={isoOf(r.latest.meta?.createdAt)}>{when(r.latest.meta?.createdAt)}</time>
    </>
  );
}

/** Related is how many relations each listed record has, from one traversal of them all. */
interface Related {
  count: (id: string) => number | undefined;
  /** truncated is true when the walk ran out of nodes or links, so a count may be low. */
  truncated: boolean;
}

/**
 * relatedStarts is the most records one traversal counts for: with their
 * neighbors they must fit the traversal's node bound, so half of it.
 */
const relatedStarts = 250;

/**
 * useRelated counts the relations of the records a view lists with one
 * depth-1 traversal from all of them, rather than a request per row.
 */
function useRelated(ids: string[]): Related {
  const q = useQuery(
    HorizonService.method.traverse,
    {
      start: ids.slice(0, relatedStarts).map((id) => ({ type: ResourceType.RECORD, id })),
      direction: Direction.BOTH,
      maxDepth: 1,
      maxNodes: 500,
      maxLinks: 2000,
    },
    { enabled: ids.length > 0 },
  );
  const counts = useMemo(() => {
    const m = new Map<string, number>();
    for (const l of q.data?.links ?? []) {
      if (l.kind.case !== "relation") continue;
      for (const end of [l.from?.id, l.to?.id]) if (end && ids.includes(end)) m.set(end, (m.get(end) ?? 0) + 1);
    }
    return m;
  }, [q.data, ids]);
  // A depth-1 walk always stops at its depth; only running out of nodes or
  // links leaves a count short.
  const limits = q.data?.truncation?.limitsReached ?? [];
  const counted = new Set(ids.slice(0, relatedStarts));
  return {
    count: (id) => (q.data && counted.has(id) ? (counts.get(id) ?? 0) : undefined),
    truncated: limits.includes("max_nodes") || limits.includes("max_links") || ids.length > relatedStarts,
  };
}

const stateOfKind = (s: RecordState["state"]) => create(RecordStateSchema, { state: s });

/**
 * Exploration lists interests and possibilities compactly, with their
 * state, recent contributions, memberships, and relations, and makes the
 * usual moves one step: set a possibility aside or revisit it, relate it,
 * or adopt it as something new, keeping its identity (docs/ux.md §4).
 * Inquiries related to the scope and records in no area sit beside them.
 */
export function Exploration() {
  const search = useShellSearch();
  const scope = scopeOf(search);
  const ideas = useScopedRecords(["possibility", "interest"]);
  const inquiries = useScopedRecords(["inquiry"]);
  const unassigned = useQuery(HorizonService.method.listRecords, { scope: { scope: { case: "unassigned", value: {} } }, pageSize: 50 }, { enabled: scope.kind === "global" });
  const recent = useRecentContributions();
  // The adopt dialog lives here, not in its row: a change made elsewhere
  // can move the row between sections while the dialog is open, and that
  // must not throw away what the person typed.
  const [adoptingId, setAdoptingId] = useState<string | null>(null);
  const listedInquiries = inquiries.records ?? [];
  const records = ideas.records ?? [];
  const adopting = adoptingId ? [...records, ...listedInquiries, ...(unassigned.data?.records ?? [])].find((r) => r.id === adoptingId) : undefined;
  const related = useRelated([...records, ...listedInquiries, ...(unassigned.data?.records ?? [])].map((r) => r.id).filter((id, i, all) => all.indexOf(id) === i));
  const possibilities = records.filter((r) => r.payload.case === "possibility");
  const interests = records.filter((r) => r.payload.case === "interest");
  const current = (r: RecordMessage) =>
    r.payload.case === "possibility"
      ? r.payload.value.state === PossibilityState.OPEN || r.payload.value.state === PossibilityState.SET_ASIDE
      : r.payload.case === "interest"
        ? r.payload.value.state !== InterestState.RETIRED
        : r.payload.case === "inquiry"
          ? r.payload.value.state === InquiryState.OPEN || r.payload.value.state === InquiryState.PAUSED
          : true;

  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Exploration
        </h1>
        <p>Interests and possibilities kept for considering. None of them is a task, and none needs a deadline or a measure.</p>
      </div>
      <ExplorationTabs current="ideas" />
      {ideas.isPending ? <Loading /> : null}
      {ideas.scopeGone ? <RecordList list={ideas} caption="Exploration" empty="" /> : null}
      {ideas.records ? (
        <>
          <IdeaSection title="Possibilities" records={possibilities} current={current} recent={recent} related={related} onAdopt={setAdoptingId} empty="No possibility in this scope. Capture one with New possibility." />
          <IdeaSection title="Interests" records={interests} current={current} recent={recent} related={related} onAdopt={setAdoptingId} empty="No interest in this scope." />
          {ideas.hasMore ? (
            <p className="truncated">
              The first {records.length} are shown.{" "}
              <button type="button" className="link-button" onClick={ideas.more}>
                Show more
              </button>
            </p>
          ) : null}
          <IdeaSection
            title="Inquiries"
            records={listedInquiries.filter(current)}
            current={() => true}
            recent={recent}
            related={related}
            onAdopt={setAdoptingId}
            empty="No open or paused inquiry in this scope."
          />
          {inquiries.hasMore ? (
            <p className="truncated">
              Only the first inquiries are read here.{" "}
              <Link to="/inquiries" search={scopeParams(search)}>
                See every inquiry
              </Link>
            </p>
          ) : null}
          {related.truncated ? <p className="truncated">There are more relations than one read follows, so some relation counts may be low.</p> : null}
          {scope.kind === "global" ? (
            <section className="section" aria-label="In no area">
              <h2>In no area</h2>
              <p className="muted">Records nobody has placed in an area yet. That is fine: capture needs no taxonomy.</p>
              {unassigned.data && unassigned.data.records.length === 0 ? <p className="muted">Every record belongs to an area.</p> : null}
              <ul className="direction">
                {unassigned.data?.records.map((r) => (
                  <IdeaRow key={r.id} record={r} recent={recent} related={related} onAdopt={setAdoptingId} />
                ))}
              </ul>
              {unassigned.data?.nextPageToken ? (
                <p className="truncated">
                  The first 50 are shown.{" "}
                  <Link to="." search={(prev) => ({ ...prev, area: undefined, descendants: undefined, unassigned: true })}>
                    Show every record in no area
                  </Link>
                </p>
              ) : null}
            </section>
          ) : null}
        </>
      ) : null}
      {adopting ? (
        <TransitionDialog
          record={adopting}
          to={adoptedState()}
          onClose={() => {
            setAdoptingId(null);
          }}
        />
      ) : null}
    </section>
  );
}

function IdeaSection({
  title,
  records,
  current,
  recent,
  related,
  onAdopt,
  empty,
}: {
  title: string;
  records: RecordMessage[];
  current: (r: RecordMessage) => boolean;
  recent: Recents;
  related: Related;
  onAdopt: (id: string) => void;
  empty: string;
}) {
  const live = records.filter(current);
  const past = records.filter((r) => !current(r));
  return (
    <section className="section" aria-label={title}>
      <h2>{title}</h2>
      {records.length === 0 ? <p className="muted">{empty}</p> : null}
      <ul className="direction">
        {live.map((r) => (
          <IdeaRow key={r.id} record={r} recent={recent} related={related} onAdopt={onAdopt} />
        ))}
      </ul>
      {past.length > 0 ? (
        <details className="retracted">
          <summary>
            {title === "Possibilities" ? "Adopted or rejected" : "Retired"} ({past.length})
          </summary>
          <ul className="direction">
            {past.map((r) => (
              <IdeaRow key={r.id} record={r} recent={recent} related={related} onAdopt={onAdopt} />
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  );
}

/** quickMoves are the one-step state changes a row offers, by its current state. */
function quickMoves(r: RecordMessage): { label: string; to: RecordState }[] {
  if (r.payload.case === "possibility") {
    if (r.payload.value.state === PossibilityState.OPEN) return [{ label: "Set aside", to: stateOfKind({ case: "possibility", value: PossibilityState.SET_ASIDE }) }];
    if (r.payload.value.state === PossibilityState.SET_ASIDE) return [{ label: "Revisit", to: stateOfKind({ case: "possibility", value: PossibilityState.OPEN }) }];
  }
  if (r.payload.case === "interest") {
    if (r.payload.value.state === InterestState.ACTIVE) return [{ label: "Let it rest", to: stateOfKind({ case: "interest", value: InterestState.DORMANT }) }];
    if (r.payload.value.state === InterestState.DORMANT) return [{ label: "Take it up again", to: stateOfKind({ case: "interest", value: InterestState.ACTIVE }) }];
  }
  return [];
}

function IdeaRow({ record: r, recent, related, onAdopt }: { record: RecordMessage; recent: Recents; related: Related; onAdopt: (id: string) => void }) {
  const search = useShellSearch();
  const areas = useAreas();
  const queryClient = useQueryClient();
  const transition = useMutation(HorizonService.method.transitionRecord);
  const { open: relating, opener: relateOpener, show: showRelate, hide: hideRelate } = useFormToggle();
  const [failure, setFailure] = useState<Failure | null>(null);
  const state = stateOf(r);
  const names = r.areaIds.map((id) => areas.entries?.find((e) => e.area?.id === id)?.area?.name ?? "an archived area");
  const relatedCount = related.count(r.id);
  const canAdopt =
    r.payload.case === "possibility" && (r.payload.value.state === PossibilityState.OPEN || r.payload.value.state === PossibilityState.SET_ASIDE);

  const move = async (label: string, to: RecordState) => {
    setFailure(null);
    try {
      await transition.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation: { recordId: r.id, expectedRevision: r.meta?.revision ?? 0n, to } });
      announce(`${label}: ${r.title}.`);
      await queryClient.invalidateQueries();
    } catch (err) {
      setFailure(failureOf(err));
    }
  };

  return (
    <li className={search.record === r.id ? "direction-row selected" : "direction-row"} aria-current={search.record === r.id ? "true" : undefined}>
      <div className="row-head">
        <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: r.id })}>
          {r.title}
        </Link>
        {isDemo(r.externalKeys) ? <span className="demo-tag">demo</span> : null}
        <span className="row-kind">{kindOf(r)}</span>
        <span className={`state ${state.replaceAll(" ", "-")}`}>{state}</span>
        <span className="row-areas">{names.length > 0 ? names.join(" · ") : "No area"}</span>
      </div>
      <p className="row-fact muted">
        <RecentText recents={recent} id={r.id} />
        {relatedCount !== undefined ? ` · ${relatedCount === 1 ? "1 relation" : `${String(relatedCount)} relations`}` : ""}
      </p>
      <div className="row-actions">
        {quickMoves(r).map((m) => (
          <button key={m.label} type="button" className="link-button" disabled={transition.isPending} onClick={() => void move(m.label, m.to)}>
            {m.label}
            <span className="visually-hidden"> {r.title}</span>
          </button>
        ))}
        {!relating ? (
          <button ref={relateOpener} type="button" className="link-button" onClick={showRelate}>
            Relate<span className="visually-hidden"> {r.title}</span>
          </button>
        ) : null}
        {canAdopt ? (
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onAdopt(r.id);
            }}
          >
            Adopt<span className="visually-hidden"> {r.title}</span>
          </button>
        ) : null}
      </div>
      {failure ? (
        <p className="error-text" role="alert">
          Not changed: {failure.message}
        </p>
      ) : null}
      {relating ? <AddRelation record={r} onDone={hideRelate} /> : null}
    </li>
  );
}
