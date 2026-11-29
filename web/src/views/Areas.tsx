import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useId, useRef, useState } from "react";

import { Loading } from "../components/RecordTable";
import type { AreaEntry } from "../gen/horizon/v1/service_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { descendantsOf, moved, parentsOf, pathLabel } from "../lib/areaTree";
import { failureOf, type Failure } from "../lib/errors";
import { searchFor } from "../lib/scope";
import { announce } from "../shell/announce";
import { useAreas } from "../shell/areas";
import { remember, remembered } from "../shell/prefs";
import { neighborOf, stepPosition, useReorder, type Step } from "./areas/actions";
import { useOrganize } from "./areas/Organize";

/** explain says what a refused area change means for the person, beside the service's own words. */
function explain(f: Failure, name: string): string {
  if (f.reason === "cycle") return `That would put ${name} inside itself, so nothing moved: the place chosen is now beneath it. The tree is shown as it stands.`;
  if (f.conflict) return "Something it depends on changed since this was shown, so nothing was changed. The tree is shown as it stands now; try again from it, and any choices made for placements are kept.";
  if (f.reason === "invalid_anchor") return "The area it was to sit beside has moved, so nothing was changed. Try again from the tree as it stands.";
  return "Nothing was changed; the service's reason follows.";
}

/** Refusal says what did not happen and why, in the person's terms first and then the service's own words. */
function Refusal({ verb, failure, name }: { verb: string; failure: Failure; name: string }) {
  return (
    <div className="problem" role="alert">
      <p>
        <strong>{verb}.</strong> {explain(failure, name)}
      </p>
      <p className="muted">{failure.message}</p>
    </div>
  );
}

/**
 * Areas is where areas are arranged: created, renamed and described,
 * reordered among their siblings by drag or by Move up and Move down,
 * moved under another parent or to the top, and archived or restored. Order
 * and nesting change how things are arranged, never what they mean: no
 * record's state, priority, placement, or allocation follows an area, and
 * archiving an area archives neither its children nor its records
 * (docs/ux.md §3).
 */
export function Areas() {
  const [showArchived, setShowArchived] = useState(() => remembered("horizon.areas.archived", false));
  const areas = useAreas({ archived: showArchived });
  const all = useAreas({ archived: true });
  const entries = areas.entries ?? [];
  const { reorder } = useReorder();
  const [dragging, setDragging] = useState<AreaEntry | null>(null);
  const [notice, setNotice] = useState("");

  const dropOn = async (target: AreaEntry) => {
    const from = dragging;
    setDragging(null);
    if (!from?.area || !target.area || from.area.id === target.area.id) return;
    if (from.area.parentId !== target.area.parentId) {
      setNotice(`Dragging reorders an area among its siblings. To put ${from.area.name} under another area, use Manage, then Move.`);
      return;
    }
    const siblings = entries.filter((e) => e.area?.parentId === target.area?.parentId).map((e) => e.area?.id);
    // Dropped on a sibling: before it, or after it when it was dragged down.
    const down = siblings.indexOf(from.area.id) < siblings.indexOf(target.area.id);
    const f = await reorder(from, down ? { afterId: target.area.id } : { beforeId: target.area.id });
    setNotice(f ? `${from.area.name} was not moved: ${f.message} ${explain(f, from.area.name)}` : `Moved ${from.area.name} ${down ? "after" : "before"} ${target.area.name}.`);
    if (!f) announce(`Moved ${from.area.name} ${down ? "after" : "before"} ${target.area.name}.`);
  };

  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Areas
        </h1>
        <p>
          Areas organize what you know and where you are headed; they are not permissions. Arranging them changes no record&apos;s state, priority, placement,
          or allocation, and nothing is inherited from a parent.
        </p>
      </div>
      <NewArea entries={all.entries ?? []} />
      <label className="toggle">
        <input
          type="checkbox"
          checked={showArchived}
          onChange={(e) => {
            setShowArchived(e.target.checked);
            remember("horizon.areas.archived", e.target.checked);
          }}
        />
        Show archived areas
      </label>
      <p className="truncated" role="status">
        {notice}
      </p>
      {areas.isPending ? <Loading /> : null}
      {areas.complete && entries.length === 0 ? <p className="muted">{showArchived ? "There are no areas." : "There are no areas yet; create one above."}</p> : null}
      <ol className="area-list" aria-label="Areas, in order">
        {entries.map((e) =>
          e.area ? (
            <AreaRow
              key={e.area.id}
              entry={e}
              visible={entries}
              all={all.entries ?? []}
              dragging={dragging}
              onDragStart={() => {
                setDragging(e);
              }}
              onDragEnd={() => {
                setDragging(null);
              }}
              onDrop={() => void dropOn(e)}
            />
          ) : null,
        )}
      </ol>
    </section>
  );
}

function NewArea({ entries }: { entries: AreaEntry[] }) {
  const id = useId();
  const queryClient = useQueryClient();
  const create = useMutation(HorizonService.method.createArea);
  const [key, setKey] = useState(() => crypto.randomUUID());
  const [failure, setFailure] = useState<Failure | null>(null);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [parent, setParent] = useState("");
  const submit = async () => {
    if (!name.trim()) return;
    setFailure(null);
    try {
      await create.mutateAsync({
        idempotencyKey: key,
        mutation: { name: name.trim(), description: description.trim(), ...(parent ? { parentId: parent } : {}) },
      });
      announce(`Created the area ${name.trim()}.`);
      setName("");
      setDescription("");
      setKey(crypto.randomUUID());
      await queryClient.invalidateQueries();
    } catch (err) {
      const f = failureOf(err);
      setFailure(f);
      // An answer that may have been lost retries as the same attempt.
      if (!f.unconfirmed) setKey(crypto.randomUUID());
    }
  };
  return (
    <form
      className="filters new-area"
      aria-label="New area"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <div className="field">
        <label htmlFor={`${id}-name`}>New area</label>
        <input id={`${id}-name`} className="input" required value={name} onChange={(e) => { setName(e.target.value); }} placeholder="Name" />
      </div>
      <div className="field">
        <label htmlFor={`${id}-description`}>Description</label>
        <input id={`${id}-description`} className="input" value={description} onChange={(e) => { setDescription(e.target.value); }} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-parent`}>Under</label>
        <select id={`${id}-parent`} className="input" value={parent} onChange={(e) => { setParent(e.target.value); }}>
          <option value="">Nothing: a top-level area</option>
          {entries.map((e) =>
            e.area && !e.area.archived ? (
              <option key={e.area.id} value={e.area.id}>
                {pathLabel(e.area.id, entries)}
              </option>
            ) : null,
          )}
        </select>
      </div>
      <button type="submit" className="button" disabled={create.isPending || !name.trim()}>
        {create.isPending ? "Creating…" : "Create area"}
      </button>
      {failure ? (
        <p className="error-text" role="alert">
          {failure.unconfirmed ? "Could not confirm it was created; creating again will not make a second one. " : "Not created: "}
          {failure.message}
        </p>
      ) : null}
    </form>
  );
}

interface RowProps {
  entry: AreaEntry;
  visible: AreaEntry[];
  all: AreaEntry[];
  dragging: AreaEntry | null;
  onDragStart: () => void;
  onDragEnd: () => void;
  onDrop: () => void;
}

function AreaRow({ entry, visible, all, dragging, onDragStart, onDragEnd, onDrop }: RowProps) {
  const area = entry.area;
  const [open, setOpen] = useState(false);
  const manage = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  if (!area) return null;
  return (
    <li
      className={`area-row${area.archived ? " archived" : ""}`}
      style={{ paddingLeft: `calc(var(--space-2) + ${String(entry.depth)} * 1.5rem)` }}
      onDragOver={(ev) => {
        if (dragging) ev.preventDefault();
      }}
      onDrop={(ev) => {
        ev.preventDefault();
        onDrop();
      }}
    >
      <div className="area-line">
        <div
          className="area-head drag-handle"
          draggable
          onDragStart={(ev) => {
            ev.dataTransfer.setData("text/plain", area.id);
            ev.dataTransfer.effectAllowed = "move";
            onDragStart();
          }}
          onDragEnd={onDragEnd}
        >
          <p className="row-head">
            <Link className="row-title" draggable={false} to="/" search={(prev) => searchFor({ kind: "area", areaId: area.id, descendants: true }, prev)}>
              {area.name}
            </Link>
            {area.archived ? <span className="state archived">archived</span> : null}
            {entry.archivedAncestor ? <span className="muted">under an archived area</span> : null}
          </p>
          {area.description ? <p className="row-fact muted">{area.description}</p> : null}
        </div>
        <button
          ref={manage}
          type="button"
          className="link-button"
          aria-expanded={open}
          aria-controls={panelId}
          onClick={() => {
            setOpen(!open);
          }}
        >
          Manage<span className="visually-hidden"> {area.name}</span>
        </button>
      </div>
        {open ? (
          <div
            id={panelId}
            className="arrange-panel"
            role="group"
            aria-label={`Manage ${area.name}`}
            onKeyDown={(ev) => {
              if (ev.key === "Escape") {
                setOpen(false);
                manage.current?.focus();
              }
            }}
          >
            <Describe entry={entry} />
            <Order entry={entry} visible={visible} />
            <Move entry={entry} all={all} />
            <Archive entry={entry} all={all} />
          </div>
        ) : null}
    </li>
  );
}

function Describe({ entry }: { entry: AreaEntry }) {
  const area = entry.area;
  const id = useId();
  const queryClient = useQueryClient();
  const update = useMutation(HorizonService.method.updateArea);
  // The draft begins from one version of the area and is saved against
  // it, so an edit made elsewhere meanwhile is refused rather than
  // overwritten. Untouched, the draft follows the area as it changes.
  const baseOf = (a: typeof area) => ({ revision: a?.meta?.revision ?? 0n, name: a?.name ?? "", description: a?.description ?? "" });
  const [base, setBase] = useState(() => baseOf(area));
  const [name, setName] = useState(base.name);
  const [description, setDescription] = useState(base.description);
  const [failure, setFailure] = useState<Failure | null>(null);
  const untouched = name === base.name && description === base.description;
  if (area && untouched && (area.meta?.revision ?? 0n) !== base.revision) {
    const next = baseOf(area);
    setBase(next);
    setName(next.name);
    setDescription(next.description);
  }
  if (!area) return null;
  const nameChanged = name.trim() !== base.name;
  const descriptionChanged = description.trim() !== base.description;
  const restart = () => {
    const next = baseOf(area);
    setBase(next);
    setName(next.name);
    setDescription(next.description);
    setFailure(null);
  };
  const save = async () => {
    setFailure(null);
    const assign = [...(nameChanged ? ["name"] : []), ...(descriptionChanged && description.trim() !== "" ? ["description"] : [])];
    const clear = descriptionChanged && description.trim() === "" ? ["description"] : [];
    try {
      await update.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: {
          areaId: area.id,
          expectedRevision: base.revision,
          patch: { name: name.trim(), description: description.trim() },
          updateMask: { paths: assign },
          ...(clear.length > 0 ? { clearMask: { paths: clear } } : {}),
        },
      });
      announce(`Saved ${name.trim()}.`);
      // The saved values are the new base; the area's next version brings
      // its revision, and saving waits for it.
      setBase({ revision: -1n, name: name.trim(), description: description.trim() });
      setName(name.trim());
      setDescription(description.trim());
      await queryClient.invalidateQueries();
    } catch (err) {
      setFailure(failureOf(err));
      await queryClient.invalidateQueries();
    }
  };
  return (
    <form
      className="area-describe"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="field">
        <label htmlFor={`${id}-name`}>Name</label>
        <input id={`${id}-name`} className="input" required value={name} onChange={(e) => { setName(e.target.value); }} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-description`}>Description</label>
        <textarea id={`${id}-description`} className="input" rows={2} value={description} onChange={(e) => { setDescription(e.target.value); }} />
      </div>
      <button type="submit" className="button" disabled={!(nameChanged || descriptionChanged) || !name.trim() || update.isPending || base.revision < 0n}>
        {update.isPending ? "Saving…" : "Save name and description"}
      </button>
      {failure ? (
        <>
          <Refusal verb="Not saved" failure={failure} name={area.name} />
          {failure.conflict ? (
            <button type="button" className="link-button" onClick={restart}>
              Start again from the current version
            </button>
          ) : null}
        </>
      ) : null}
    </form>
  );
}

function Order({ entry, visible }: { entry: AreaEntry; visible: AreaEntry[] }) {
  const { reorder, pending } = useReorder();
  const [failure, setFailure] = useState<Failure | null>(null);
  const name = entry.area?.name ?? "";
  const step = async (s: Step) => {
    const n = neighborOf(entry, visible, s);
    if (!n) return;
    setFailure(null);
    const f = await reorder(entry, stepPosition(n, s));
    if (f) setFailure(f);
    else announce(`Moved ${name} ${s} among its siblings.`);
  };
  const up = neighborOf(entry, visible, "up");
  const down = neighborOf(entry, visible, "down");
  return (
    <div className="arrange-actions" role="group" aria-label={`Order of ${name} among its siblings`}>
      <button type="button" className="button" disabled={!up || pending} onClick={() => void step("up")}>
        Move up
      </button>
      <button type="button" className="button" disabled={!down || pending} onClick={() => void step("down")}>
        Move down
      </button>
      {failure ? (
        <Refusal verb="Not moved" failure={failure} name={name} />
      ) : null}
    </div>
  );
}

function Move({ entry, all }: { entry: AreaEntry; all: AreaEntry[] }) {
  const area = entry.area;
  const id = useId();
  const organize = useOrganize();
  const [to, setTo] = useState(area?.parentId ?? "");
  const [failure, setFailure] = useState<Failure | null>(null);
  if (!area) return null;
  const parents = parentsOf(all);
  // Its own descendants are left out: the service refuses a cycle, and a
  // concurrent move that would make one is refused there too.
  const beneath = descendantsOf(area.id, parents);
  const options = all.filter((e) => e.area && e.area.id !== area.id && !beneath.has(e.area.id) && !e.area.archived);
  const move = async () => {
    setFailure(null);
    const outcome = await organize.propose({
      mutations: [
        {
          operation: {
            case: "moveArea",
            value: { areaId: area.id, expectedRevision: area.meta?.revision ?? 0n, destination: to ? { case: "parentId", value: to } : { case: "root", value: {} } },
          },
        },
      ],
      rationale: "",
      parents: moved(parents, area.id, to || undefined),
      order: all.filter((e) => e.area && !e.area.archived).map((e) => e.area?.id ?? ""),
      areasOf: (subject) => subject.areaIds,
    });
    if (outcome.kind === "applied") announce(`Moved ${area.name} ${to ? `under ${all.find((e) => e.area?.id === to)?.area?.name ?? "another area"}` : "to the top level"}.`);
    else if (outcome.kind === "refused") setFailure(outcome.failure);
    else announce("Nothing was moved.");
  };
  return (
    <div className="area-move">
      <div className="field">
        <label htmlFor={`${id}-to`}>Move {area.name} under</label>
        <select id={`${id}-to`} className="input" value={to} onChange={(e) => { setTo(e.target.value); }}>
          <option value="">Nothing: the top level</option>
          {options.map((e) =>
            e.area ? (
              <option key={e.area.id} value={e.area.id}>
                {pathLabel(e.area.id, all)}
              </option>
            ) : null,
          )}
        </select>
      </div>
      <p className="arrange-note">It keeps its records, children, and their placements and states; nothing is inherited from where it goes.</p>
      <button type="button" className="button" disabled={organize.busy || to === (area.parentId ?? "")} onClick={() => void move()}>
        {organize.busy ? "Moving…" : "Move"}
      </button>
      {failure ? (
<Refusal verb="Not moved" failure={failure} name={area.name} />
      ) : null}
      {organize.dialog}
    </div>
  );
}

function Archive({ entry, all }: { entry: AreaEntry; all: AreaEntry[] }) {
  const area = entry.area;
  const queryClient = useQueryClient();
  const archive = useMutation(HorizonService.method.archiveArea);
  const restore = useMutation(HorizonService.method.restoreArea);
  const [failure, setFailure] = useState<Failure | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  if (!area) return null;
  const children = all.filter((e) => e.area?.parentId === area.id).length;
  const act = async () => {
    setFailure(null);
    const mutation = { areaId: area.id, expectedRevision: area.meta?.revision ?? 0n };
    try {
      if (area.archived) await restore.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation });
      else await archive.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation });
      announce(area.archived ? `Restored ${area.name}.` : `Archived ${area.name}. Its records and child areas are unchanged.`);
      await queryClient.invalidateQueries();
      // A row archived out of view takes its controls with it; focus goes to the view.
      requestAnimationFrame(() => {
        if (!button.current?.isConnected) document.getElementById("view-title")?.focus();
      });
    } catch (err) {
      setFailure(failureOf(err));
      await queryClient.invalidateQueries();
    }
  };
  return (
    <div className="area-archive">
      <p className="arrange-note">
        {area.archived
          ? `Restoring ${area.name} puts it back in the drawer and the area pickers.`
          : `Archiving ${area.name} hides it from the drawer and the area pickers. ${children > 0 ? `Its ${children === 1 ? "child area stays" : `${String(children)} child areas stay`} as ${children === 1 ? "it is" : "they are"}, and its` : "Its"} records keep their memberships, states, and placements: they stay reachable through Show archived areas, their other areas, and search.`}
      </p>
      <button ref={button} type="button" className="button" disabled={archive.isPending || restore.isPending} onClick={() => void act()}>
        {area.archived ? `Restore ${area.name}` : `Archive ${area.name}`}
      </button>
      {failure ? (
        <Refusal verb="Not changed" failure={failure} name={area.name} />
      ) : null}
    </div>
  );
}
