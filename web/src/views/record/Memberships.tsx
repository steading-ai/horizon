import { Link } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";

import type { Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { parentsOf } from "../../lib/areaTree";
import type { Failure } from "../../lib/errors";
import { searchFor } from "../../lib/scope";
import { announce } from "../../shell/announce";
import { useAreas } from "../../shell/areas";
import { useOrganize } from "../areas/Organize";

/**
 * Memberships lists the areas a record belongs to, each a route to that
 * scope, and edits them with a searchable multi-select. A record is one
 * record in however many areas: the edit changes its memberships, never
 * copies it (docs/ux.md §3).
 */
export function Memberships({ record }: { record: RecordMessage }) {
  // Archived areas are named too: a record in one stays in it, visibly.
  const areas = useAreas({ archived: true });
  const [editing, setEditing] = useState(false);
  const editButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef(false);
  useEffect(() => {
    if (!editing && returnFocus.current) {
      returnFocus.current = false;
      editButton.current?.focus();
    }
  }, [editing]);
  const areaOf = (id: string) => areas.entries?.find((e) => e.area?.id === id)?.area;
  return (
    <section className="detail-section" aria-labelledby="memberships-heading">
      <div className="section-head">
        <h3 id="memberships-heading">Areas</h3>
        {!editing ? (
          <button
            ref={editButton}
            type="button"
            className="link-button"
            onClick={() => {
              setEditing(true);
            }}
          >
            Edit areas
          </button>
        ) : null}
      </div>
      {editing ? (
        <MembershipEditor
          record={record}
          onDone={() => {
            returnFocus.current = true;
            setEditing(false);
          }}
        />
      ) : record.areaIds.length === 0 ? (
        <p className="muted">Unassigned.</p>
      ) : (
        <ul className="plain-list link-list">
          {record.areaIds.map((id) => (
            <li key={id}>
              <Link to="." search={(prev) => searchFor({ kind: "area", areaId: id, descendants: false }, prev)}>
                {areaOf(id)?.name ?? "An area that is not available"}
              </Link>
              {areaOf(id)?.archived ? <span className="muted"> (archived)</span> : null}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function MembershipEditor({ record, onDone }: { record: RecordMessage; onDone: () => void }) {
  const all = useAreas({ archived: true });
  const id = useId();
  const organize = useOrganize();
  const [chosen, setChosen] = useState<string[]>(record.areaIds);
  const [filter, setFilter] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  // Archived areas are offered only where the record already is, so a
  // membership in one can be seen and removed, never newly made.
  const shown = (all.entries ?? []).filter(
    (e) => e.area && (!e.area.archived || record.areaIds.includes(e.area.id)) && e.area.name.toLowerCase().includes(filter.trim().toLowerCase()),
  );

  // A change that would strand one of the record's area placements asks
  // what becomes of each before anything is saved.
  const save = async () => {
    setFailure(null);
    const entries = all.entries ?? [];
    const outcome = await organize.propose({
      mutations: [{ operation: { case: "setRecordAreas", value: { recordId: record.id, expectedRevision: record.meta?.revision ?? 0n, areaIds: chosen } } }],
      rationale: "",
      parents: parentsOf(entries),
      order: entries.filter((e) => e.area && !e.area.archived).map((e) => e.area?.id ?? ""),
      areasOf: (subject) => (subject.id === record.id ? chosen : subject.areaIds),
    });
    if (outcome.kind === "applied") {
      announce("Areas saved.");
      onDone();
    } else if (outcome.kind === "refused") setFailure(outcome.failure);
    else announce("Nothing was changed.");
  };

  return (
    <div className="membership-editor">
      <label htmlFor={`${id}-filter`} className="visually-hidden">
        Find an area
      </label>
      <input
        id={`${id}-filter`}
        className="input"
        type="search"
        placeholder="Find an area"
        value={filter}
        onChange={(e) => {
          setFilter(e.target.value);
        }}
      />
      <fieldset className="checklist">
        <legend className="visually-hidden">Areas this record belongs to</legend>
        {shown.map((e) =>
          e.area ? (
            <label key={e.area.id} className="toggle" style={{ paddingLeft: e.depth * 14 }}>
              <input
                type="checkbox"
                checked={chosen.includes(e.area.id)}
                onChange={(ev) => {
                  const areaId = e.area?.id ?? "";
                  setChosen(ev.target.checked ? [...chosen, areaId] : chosen.filter((x) => x !== areaId));
                }}
              />
              {e.area.name}
              {e.area.archived ? <span className="muted"> (archived)</span> : null}
            </label>
          ) : null,
        )}
        {shown.length === 0 ? <p className="muted">No area matches.</p> : null}
      </fieldset>
      {failure ? (
        <p className="error-text" role="alert">
          {failure.conflict
            ? "Not saved: something it depends on changed since this was shown. Check the areas and save again; any choices made for placements are kept. "
            : "Not saved: "}
          {failure.message}
        </p>
      ) : null}
      <div className="dialog-actions">
        <button type="button" className="button" onClick={onDone} disabled={organize.busy}>
          Cancel
        </button>
        <button type="button" className="button primary" onClick={() => void save()} disabled={organize.busy || !all.complete}>
          {organize.busy ? "Saving…" : "Save areas"}
        </button>
      </div>
      {organize.dialog}
    </div>
  );
}
