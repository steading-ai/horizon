import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";

import type { Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { searchFor } from "../../lib/scope";
import { announce } from "../../shell/announce";
import { useAreas } from "../../shell/areas";

/**
 * Memberships lists the areas a record belongs to, each a route to that
 * scope, and edits them with a searchable multi-select. A record is one
 * record in however many areas: the edit changes its memberships, never
 * copies it (docs/ux.md §3).
 */
export function Memberships({ record }: { record: RecordMessage }) {
  const areas = useAreas();
  const [editing, setEditing] = useState(false);
  const editButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef(false);
  useEffect(() => {
    if (!editing && returnFocus.current) {
      returnFocus.current = false;
      editButton.current?.focus();
    }
  }, [editing]);
  const nameOf = (id: string) => areas.entries?.find((e) => e.area?.id === id)?.area?.name ?? id;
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
        <ul className="plain-list">
          {record.areaIds.map((id) => (
            <li key={id}>
              <Link to="." search={(prev) => searchFor({ kind: "area", areaId: id, descendants: false }, prev)}>
                {nameOf(id)}
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function MembershipEditor({ record, onDone }: { record: RecordMessage; onDone: () => void }) {
  const areas = useAreas();
  const id = useId();
  const queryClient = useQueryClient();
  const set = useMutation(HorizonService.method.setRecordAreas);
  const [chosen, setChosen] = useState<string[]>(record.areaIds);
  const [filter, setFilter] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  const shown = (areas.entries ?? []).filter((e) => e.area && e.area.name.toLowerCase().includes(filter.trim().toLowerCase()));

  const save = async () => {
    setFailure(null);
    try {
      await set.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: { recordId: record.id, expectedRevision: record.meta?.revision ?? 0n, areaIds: chosen },
      });
      announce("Areas saved.");
      await queryClient.invalidateQueries();
      onDone();
    } catch (err) {
      setFailure(failureOf(err));
    }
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
            </label>
          ) : null,
        )}
        {shown.length === 0 ? <p className="muted">No area matches.</p> : null}
      </fieldset>
      {failure ? (
        <p className="error-text" role="alert">
          {failure.conflict ? "The record changed since this was shown; check its areas and save again. " : "Not saved: "}
          {failure.message}
        </p>
      ) : null}
      <div className="dialog-actions">
        <button type="button" className="button" onClick={onDone} disabled={set.isPending}>
          Cancel
        </button>
        <button type="button" className="button primary" onClick={() => void save()} disabled={set.isPending}>
          {set.isPending ? "Saving…" : "Save areas"}
        </button>
      </div>
    </div>
  );
}
