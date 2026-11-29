import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";

import { Loading, Problem } from "../components/RecordTable";
import { HorizonService, PlacementSource, type RoadmapEntry } from "../gen/horizon/v1/service_pb";
import type { Roadmap as RoadmapData } from "../lib/direction";
import { failureOf, type Failure } from "../lib/errors";
import { isDemo, kindOf, stateOf } from "../lib/format";
import {
  groupsOf,
  horizonOf,
  movedBefore,
  own,
  pinnedOf,
  placementChange,
  positionFor,
  reservedHorizon,
  sameOrder,
  sequencingOf,
  type Change,
  type Group,
  type Sequencing,
} from "../lib/roadmap";
import { scopeOf, searchFor, type Scope } from "../lib/scope";
import { announce } from "../shell/announce";
import { useShellSearch } from "../shell/search";
import { useWholeRoadmap } from "./roadmap/useRoadmap";
import { TargetDate } from "./roadmap/TargetDate";

/** arrangeId is the ID of an entry's Arrange button, where focus returns after a change. */
const arrangeId = (subject: string) => `arrange-${subject}`;

/**
 * Roadmap is the scope's outcomes and strategies by horizon, arranged
 * through its placements (docs/ux.md §3 and §4, docs/domain-model.md §9).
 * Arranging changes this scope's placement only; a record's own fields,
 * such as an outcome's target date, are edited as the record, everywhere.
 */
export function Roadmap() {
  const search = useShellSearch();
  const scope = scopeOf(search);
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  const roadmap = useWholeRoadmap(scope, caps.data?.limits?.maxPageSize, scope.kind !== "unassigned");
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Roadmap
        </h1>
        <p>Outcomes and the strategies toward them, by horizon. Horizons are labels for arranging, not dates, and arranging never commits to anything.</p>
      </div>
      {scope.kind === "unassigned" ? (
        <NoRoadmap />
      ) : roadmap.data ? (
        <Board roadmap={roadmap.data} scope={scope} />
      ) : roadmap.isError && roadmap.error ? (
        <Problem operation="Reading the roadmap" error={roadmap.error} />
      ) : (
        <Loading />
      )}
    </section>
  );
}

function NoRoadmap() {
  return (
    <p className="muted">
      Records in no area have no roadmap of their own: a placement belongs to the global roadmap or to an area.{" "}
      <Link to="." search={(prev) => searchFor({ kind: "global" }, prev)}>
        Show the global roadmap
      </Link>
    </p>
  );
}

function Board({ roadmap, scope }: { roadmap: RoadmapData; scope: Scope }) {
  const queryClient = useQueryClient();
  const set = useMutation(HorizonService.method.setPlanningPlacement);
  const remove = useMutation(HorizonService.method.removePlanningPlacement);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  // State lags a render, so a second press before it does is caught here:
  // one write at a time, or the second would carry a stale revision.
  const writing = useRef(false);
  const [dragging, setDragging] = useState<RoadmapEntry | null>(null);
  // The entry whose Arrange button takes focus once the roadmap redraws,
  // and how many redraws have looked for it, so a request whose entry never
  // comes back is dropped rather than stealing focus later.
  const focusAfter = useRef<{ id: string; tries: number } | null>(null);
  const groups = groupsOf(roadmap.entries);
  const sequencing = sequencingOf(roadmap);
  const titleOf = (id: string) => roadmap.entries.find((e) => e.subject?.id === id)?.subject?.title;

  // After a change the entry may have moved to another horizon and been
  // drawn anew, so focus goes back to its Arrange button by ID.
  useEffect(() => {
    const f = focusAfter.current;
    if (!f) return;
    const el = document.getElementById(arrangeId(f.id));
    if (el) {
      focusAfter.current = null;
      el.focus();
    } else if (++f.tries > 2) {
      focusAfter.current = null;
    }
  }, [roadmap]);

  /** run writes one change, and says whether it was made; on a failure the controls stay open where they were. */
  const run = async (e: RoadmapEntry, done: string, write: () => Promise<unknown>): Promise<boolean> => {
    if (writing.current) return false;
    writing.current = true;
    setFailure(null);
    setNotice("");
    setBusy(true);
    try {
      await write();
      announce(done);
      focusAfter.current = { id: e.subject?.id ?? "", tries: 0 };
      await queryClient.invalidateQueries();
      return true;
    } catch (err) {
      setFailure(failureOf(err));
      await queryClient.invalidateQueries();
      return false;
    } finally {
      writing.current = false;
      setBusy(false);
    }
  };

  const arrange = (e: RoadmapEntry, change: Change, done: string) =>
    run(e, done, () => set.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation: placementChange(e, scope, change) }));

  const reset = (e: RoadmapEntry, done: string) =>
    run(e, done, () =>
      remove.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: { placementId: e.placement?.id ?? "", expectedRevision: e.placement?.meta?.revision ?? 0n },
      }),
    );

  /** toGroup moves an entry to the end of a horizon's own placements there. */
  const toGroup = (e: RoadmapEntry, g: Group) => {
    const order = [...g.entries.filter((x) => own(x) && x.subject?.id !== e.subject?.id), e];
    return arrange(e, { horizon: g.horizon ?? null, position: positionFor(order, e.subject?.id ?? "") }, `Moved ${e.subject?.title ?? ""} to ${g.label}.`);
  };

  /** dropOn moves the dragged entry just before a row of a horizon, or to its end; a drop that changes nothing writes nothing. */
  const dropOn = (g: Group, beforeId: string | undefined) => {
    const e = dragging;
    setDragging(null);
    if (!e?.subject) return;
    const order = movedBefore(g.entries, e, beforeId);
    if (horizonOf(e) === g.horizon && sameOrder(order, g.entries)) return;
    if (horizonOf(e) === g.horizon && scope.kind === "area" && !own(e)) {
      // The keyboard's rule, for the mouse too: a fallback is arranged here
      // before it is reordered here.
      setNotice(`${e.subject.title} shows the global placement. To reorder it here, open Arrange and choose Arrange here first.`);
      return;
    }
    void arrange(e, { horizon: g.horizon ?? null, position: positionFor(order, e.subject.id) }, `Moved ${e.subject.title} to ${g.label}.`);
  };

  return (
    <>
      <p className="scope-note">
        {scope.kind === "global"
          ? "This is the global roadmap. An area shows a subject as placed here unless the area has its own placement for it."
          : "This area's roadmap. Each subject shows this area's own placement, or else the global one; arranging it here gives this area its own placement and leaves the global roadmap as it is."}
      </p>
      <p className="truncated" role="status">
        {notice}
      </p>
      {failure ? (
        <div className="problem" role="alert">
          <p>
            <strong>Not changed:</strong> {failure.message}
          </p>
          {failure.conflict || failure.reason === "duplicate_placement" ? <p className="muted">Someone else changed this roadmap first; it now shows their change. Try again from here.</p> : null}
        </div>
      ) : null}
      <div className="roadmap" aria-busy={busy}>
        {groups.map((g) => (
          <section
            key={g.label}
            className="horizon"
            aria-labelledby={`horizon-${g.label}`}
            onDragOver={(ev) => {
              if (dragging) ev.preventDefault();
            }}
            onDrop={(ev) => {
              ev.preventDefault();
              dropOn(g, undefined);
            }}
          >
            <h2 id={`horizon-${g.label}`}>
              {g.label} <span className="muted count">({g.entries.length})</span>
            </h2>
            {g.entries.length === 0 ? <p className="muted horizon-empty">Nothing here.</p> : null}
            <ol className="horizon-list">
              {g.entries.map((e, i, all) => (
                <EntryRow
                  key={e.subject?.id}
                  entry={e}
                  index={i}
                  group={g}
                  groups={groups}
                  scope={scope}
                  sequencing={sequencing(e.subject?.id ?? "")}
                  titleOf={titleOf}
                  busy={busy}
                  onArrange={arrange}
                  onReset={reset}
                  onToGroup={toGroup}
                  onDragStart={() => {
                    setDragging(e);
                  }}
                  onDragEnd={() => {
                    setDragging(null);
                  }}
                  onDropOnto={() => {
                    // Dropped on a row: before it, unless it is the row
                    // this one sits just above, which means after it.
                    const from = all.findIndex((x) => x.subject?.id === dragging?.subject?.id);
                    dropOn(g, from >= 0 && from === i - 1 ? all[i + 1]?.subject?.id : e.subject?.id);
                  }}
                />
              ))}
            </ol>
          </section>
        ))}
      </div>
    </>
  );
}

interface RowProps {
  entry: RoadmapEntry;
  index: number;
  group: Group;
  groups: Group[];
  scope: Scope;
  sequencing: Sequencing;
  titleOf: (id: string) => string | undefined;
  busy: boolean;
  onArrange: (e: RoadmapEntry, change: Change, done: string) => Promise<boolean>;
  onReset: (e: RoadmapEntry, done: string) => Promise<boolean>;
  onToGroup: (e: RoadmapEntry, g: Group) => Promise<boolean>;
  onDragStart: () => void;
  onDragEnd: () => void;
  onDropOnto: () => void;
}

function EntryRow(props: RowProps) {
  const { entry: e, index, group, groups, scope, sequencing, titleOf, busy } = props;
  const search = useShellSearch();
  const [open, setOpen] = useState(false);
  const [custom, setCustom] = useState("");
  const [customError, setCustomError] = useState("");
  const arrangeButton = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  const subject = e.subject;
  if (!subject) return null;
  const title = subject.title;
  const state = stateOf(subject);
  const mine = own(e);
  const pinned = pinnedOf(e);
  // Up and down reorder among this scope's own placements: a fallback's
  // rank belongs to the global roadmap, and the service lists a scope's own
  // placements ahead of fallbacks, so a fallback is arranged here first.
  const neighbor = (step: number) => {
    const n = group.entries[index + step];
    return n && own(n) && pinnedOf(n) === pinned ? n : undefined;
  };
  const up = mine ? neighbor(-1) : undefined;
  const down = mine ? neighbor(1) : undefined;
  /** act closes the controls once a change is made; a refused one leaves them open, focus where it was. */
  const act = (p: Promise<boolean>) => {
    void p.then((made) => {
      if (made) setOpen(false);
    });
  };
  // A move crosses one neighbor, so it is placed against that neighbor.
  const shiftUp = () => {
    if (up?.placement) act(props.onArrange(e, { position: { position: { case: "beforeId", value: up.placement.id } } }, `Moved ${title} up in ${group.label}.`));
  };
  const shiftDown = () => {
    if (down?.placement) act(props.onArrange(e, { position: { position: { case: "afterId", value: down.placement.id } } }, `Moved ${title} down in ${group.label}.`));
  };
  const indicator =
    scope.kind === "area" ? (mine ? "This area" : e.source === PlacementSource.GLOBAL_FALLBACK ? "Global placement" : null) : null;

  return (
    <li
      className={`roadmap-row${search.record === subject.id ? " selected" : ""}${subject.payload.case === "strategy" ? " strategy" : ""}`}
      aria-current={search.record === subject.id ? "true" : undefined}
      onDragOver={(ev) => {
        ev.preventDefault();
      }}
      onDrop={(ev) => {
        ev.preventDefault();
        ev.stopPropagation();
        props.onDropOnto();
      }}
    >
      {/* The head is the drag handle, so the controls below stay usable as text and form fields. */}
      <div
        className="row-head drag-handle"
        draggable={!busy}
        onDragStart={(ev) => {
          ev.dataTransfer.setData("text/plain", subject.id);
          ev.dataTransfer.effectAllowed = "move";
          props.onDragStart();
        }}
        onDragEnd={props.onDragEnd}
      >
        <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: subject.id })}>
          {title}
        </Link>
        {isDemo(subject.externalKeys) ? <span className="demo-tag">demo</span> : null}
        {subject.payload.case === "strategy" ? <span className="row-kind">{kindOf(subject)}</span> : null}
        <span className={`state ${state.replaceAll(" ", "-")}`}>{state}</span>
        {pinned ? <span className="pin">Pinned</span> : null}
        {indicator ? <span className={`placement-source ${mine ? "own" : "fallback"}`}>{indicator}</span> : null}
      </div>
      <Advisory sequencing={sequencing} titleOf={titleOf} />
      {subject.payload.case === "outcome" ? <TargetDate record={subject} /> : null}
      <div className="arrange">
        <button
          ref={arrangeButton}
          id={arrangeId(subject.id)}
          type="button"
          className="link-button"
          aria-expanded={open}
          aria-controls={panelId}
          disabled={busy}
          onClick={() => {
            setOpen(!open);
          }}
        >
          Arrange<span className="visually-hidden"> {title}</span>
        </button>
        {open ? (
          <div
            id={panelId}
            className="arrange-panel"
            role="group"
            aria-label={`Arrange ${title} in this view`}
            onKeyDown={(ev) => {
              if (ev.key === "Escape") {
                setOpen(false);
                arrangeButton.current?.focus();
              }
            }}
          >
            <p className="arrange-note">
              {scope.kind === "global"
                ? "Changes here are the global placement: every area without its own placement for this follows it."
                : mine
                  ? "Changes here are this area's own placement; the global roadmap stays as it is."
                  : "Arranging it here gives this area its own placement; the global roadmap stays as it is."}
            </p>
            {!mine && scope.kind === "area" && e.source === PlacementSource.GLOBAL_FALLBACK ? (
              <p className="arrange-note">
                To reorder it, choose Arrange here first: it gets this area's own placement and moves ahead of the subjects that show the global one, which
                keep their global order.
              </p>
            ) : null}
            <div className="arrange-actions">
              {groups
                .filter((g) => g.label !== group.label)
                .map((g) => (
                  <button key={g.label} type="button" className="button" onClick={() => { act(props.onToGroup(e, g)); }}>
                    Move to {g.label}
                  </button>
                ))}
              {up ? (
                <button type="button" className="button" onClick={shiftUp}>
                  Move up
                </button>
              ) : null}
              {down ? (
                <button type="button" className="button" onClick={shiftDown}>
                  Move down
                </button>
              ) : null}
              {!mine && scope.kind === "area" && e.source === PlacementSource.GLOBAL_FALLBACK ? (
                <button type="button" className="button" onClick={() => { act(props.onArrange(e, {}, `${title} now has this area's own placement.`)); }}>
                  Arrange here
                </button>
              ) : null}
              <button
                type="button"
                className="button"
                onClick={() => { act(props.onArrange(e, { pinned: !pinned }, `${pinned ? "Unpinned" : "Pinned"} ${title}.`)); }}
              >
                {pinned ? "Unpin" : "Pin"}
              </button>
              {mine && scope.kind === "area" ? (
                <button type="button" className="button" onClick={() => { act(props.onReset(e, `Reset ${title}: it follows the global placement.`)); }}>
                  Reset to the global placement
                </button>
              ) : null}
              {mine && scope.kind === "global" ? (
                <button type="button" className="button" onClick={() => { act(props.onReset(e, `Removed ${title} from the global roadmap.`)); }}>
                  Remove from the global roadmap
                </button>
              ) : null}
            </div>
            <form
              className="new-horizon"
              onSubmit={(ev) => {
                ev.preventDefault();
                const label = custom.trim();
                if (!label) return;
                if (reservedHorizon(label)) {
                  setCustomError("Unscheduled is the absence of a horizon; use Move to Unscheduled instead.");
                  return;
                }
                setCustomError("");
                act(
                  props.onToGroup(e, groups.find((g) => g.label === label) ?? { label, horizon: label, entries: [] }).then((made) => {
                    if (made) setCustom("");
                    return made;
                  }),
                );
              }}
            >
              <label htmlFor={`${panelId}-horizon`}>Move to another horizon</label>
              <input
                id={`${panelId}-horizon`}
                className="input"
                value={custom}
                placeholder="A horizon's name"
                aria-invalid={customError ? true : undefined}
                aria-describedby={customError ? `${panelId}-horizon-error` : undefined}
                onChange={(ev) => {
                  setCustom(ev.target.value);
                  setCustomError("");
                }}
              />
              <button type="submit" className="button">
                Move
              </button>
              {customError ? (
                <p id={`${panelId}-horizon-error`} className="error-text">
                  {customError}
                </p>
              ) : null}
            </form>
          </div>
        ) : null}
      </div>
    </li>
  );
}

/** Advisory says what the roadmap's links say about a subject, as advice, not as blockers. */
function Advisory({ sequencing: s, titleOf }: { sequencing: Sequencing; titleOf: (id: string) => string | undefined }) {
  const named = (ids: string[]) =>
    ids.map((id, i) => (
      <span key={id}>
        {i > 0 ? "; " : ""}
        <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: id })}>
          {titleOf(id) ?? "a record outside this roadmap"}
        </Link>
      </span>
    ));
  return (
    <>
      {s.approaches.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Advanced by:</span> {named(s.approaches)}
        </p>
      ) : null}
      {s.advances.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Advances:</span> {named(s.advances)}
        </p>
      ) : null}
      {s.after.length > 0 ? (
        <p className="row-fact muted">
          <span className="fact-label">Advisory: after</span> {named(s.after)}
        </p>
      ) : null}
      {s.before.length > 0 ? (
        <p className="row-fact muted">
          <span className="fact-label">Advisory: before</span> {named(s.before)}
        </p>
      ) : null}
    </>
  );
}
