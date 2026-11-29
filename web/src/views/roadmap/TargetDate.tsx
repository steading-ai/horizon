import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useRef, useState } from "react";

import type { Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { announce } from "../../shell/announce";
import { draftOf, patchOf } from "../record/model";

/**
 * TargetDate shows an outcome's target date and edits it in place. The
 * date is the outcome's own, so the edit is a record edit that every view
 * shows, unlike arranging this roadmap, and it says so (docs/ux.md §3).
 */
export function TargetDate({ record }: { record: RecordMessage }) {
  const id = useId();
  const queryClient = useQueryClient();
  const update = useMutation(HorizonService.method.updateRecord);
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  const editButton = useRef<HTMLButtonElement>(null);
  if (record.payload.case !== "outcome") return null;
  const current = record.payload.value.targetDate ?? "";

  const close = () => {
    setEditing(false);
    setFailure(null);
    requestAnimationFrame(() => editButton.current?.focus());
  };

  const save = async () => {
    const base = draftOf(record);
    const outcome = base.outcome;
    if (!outcome) return;
    const p = patchOf(record, base, { ...base, outcome: { ...outcome, targetDate: value } });
    if (!p) {
      close();
      return;
    }
    setFailure(null);
    try {
      await update.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutation: {
          recordId: record.id,
          expectedRevision: record.meta?.revision ?? 0n,
          patch: p.patch,
          updateMask: { paths: p.update },
          ...(p.clear.length > 0 ? { clearMask: { paths: p.clear } } : {}),
        },
      });
      announce(value ? `Set the target date of ${record.title} to ${value}.` : `Cleared the target date of ${record.title}.`);
      await queryClient.invalidateQueries();
      close();
    } catch (err) {
      setFailure(failureOf(err));
    }
  };

  if (!editing) {
    return (
      <p className="row-fact target-date">
        <span className="fact-label">Target date:</span> {current || <span className="muted">none</span>}{" "}
        <button
          ref={editButton}
          type="button"
          className="link-button"
          onClick={() => {
            setValue(current);
            setEditing(true);
          }}
        >
          Edit the outcome's date<span className="visually-hidden"> for {record.title}</span>
        </button>
      </p>
    );
  }
  return (
    <form
      className="record-edit"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <p className="record-edit-note">Editing the outcome itself: its target date changes in every view and every area, not only on this roadmap.</p>
      <label htmlFor={`${id}-date`}>Target date of {record.title}</label>
      <input
        id={`${id}-date`}
        className="input"
        type="date"
        value={value}
        aria-invalid={failure?.field ? true : undefined}
        aria-describedby={failure ? `${id}-error` : undefined}
        onChange={(e) => {
          setValue(e.target.value);
        }}
        // A form opened on purpose takes focus, so a keyboard user lands in it.
        autoFocus
      />
      <button type="submit" className="button primary" disabled={update.isPending}>
        Save date
      </button>
      <button type="button" className="link-button" onClick={close}>
        Cancel
      </button>
      {failure ? (
        <p id={`${id}-error`} className="error-text" role="alert">
          Not saved: {failure.message}
        </p>
      ) : null}
    </form>
  );
}
