import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";

import type { MessageInitShape } from "@bufbuild/protobuf";

import { RecordKind, type RecordSchema } from "../gen/horizon/v1/resources_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { announce } from "../shell/announce";
import { scopeOf, searchFor } from "../lib/scope";
import { useShellSearch } from "../shell/search";

export type CreateKind = "area" | "interest" | "inquiry" | "possibility" | "outcome" | "strategy" | "commitment";

const kinds: { kind: CreateKind; label: string; field?: { name: string; label: string } }[] = [
  { kind: "area", label: "Area" },
  { kind: "outcome", label: "Outcome", field: { name: "desiredCondition", label: "Desired condition" } },
  { kind: "inquiry", label: "Inquiry", field: { name: "question", label: "Question" } },
  { kind: "strategy", label: "Strategy", field: { name: "approach", label: "Approach" } },
  { kind: "interest", label: "Interest" },
  { kind: "possibility", label: "Possibility" },
  { kind: "commitment", label: "Commitment", field: { name: "scope", label: "Scope" } },
];

/** newKey is an idempotency key for one intended action. */
function newKey(): string {
  return crypto.randomUUID();
}

/** unconfirmed reports whether an error leaves unknown whether the server committed. */
function unconfirmed(err: ConnectError): boolean {
  return [Code.Unavailable, Code.Unknown, Code.DeadlineExceeded, Code.Canceled, Code.Aborted, Code.Internal].includes(err.code);
}

/**
 * CreateDialog creates an area or a record in the kind's initial state.
 * Nothing is shown as saved until the server confirms it. A refusal keeps
 * the draft and says why. A request whose answer was lost is retried under
 * the same idempotency key, so it is never written twice; editing the draft
 * makes it a new attempt with a new key. Closing returns focus to what
 * opened the dialog (docs/ux.md §7).
 */
export function CreateDialog({ initialKind, onClose }: { initialKind: CreateKind; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const invoker = useRef<Element | null>(document.activeElement);
  const formId = useId();
  const search = useShellSearch();
  const scope = scopeOf(search);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [kind, setKind] = useState<CreateKind>(initialKind);
  const [key, setKey] = useState(newKey);
  const [error, setError] = useState<{ message: string; unconfirmed: boolean } | null>(null);
  const createArea = useMutation(HorizonService.method.createArea);
  const createRecord = useMutation(HorizonService.method.createRecord);
  const pending = createArea.isPending || createRecord.isPending;
  const spec = kinds.find((k) => k.kind === kind) ?? kinds[0];

  useEffect(() => {
    const d = dialog.current;
    if (d && !d.open) d.showModal();
  }, []);

  /** edited starts a new attempt once the draft changes after an error. */
  const edited = () => {
    if (error) {
      setKey(newKey());
      setError(null);
    }
  };

  /** closed runs when the dialog closes, however it was closed. */
  const closed = () => {
    onClose();
    const back = invoker.current;
    requestAnimationFrame(() => {
      if (back instanceof HTMLElement && back.isConnected) back.focus();
      else document.getElementById("view-title")?.focus();
    });
  };

  const submit = async (form: FormData) => {
    setError(null);
    const text = (name: string) => {
      const v = form.get(name);
      return typeof v === "string" ? v.trim() : "";
    };
    const title = text("title");
    const extra = spec?.field ? text(spec.field.name) : "";
    try {
      if (kind === "area") {
        const res = await createArea.mutateAsync({
          idempotencyKey: key,
          mutation: { name: title, ...(scope.kind === "area" ? { parentId: scope.areaId } : {}) },
        });
        const made = res.result?.resources[0]?.resource?.resource;
        await queryClient.invalidateQueries();
        announce(`Created the area ${title}.`);
        dialog.current?.close();
        if (made?.case === "area") void navigate({ to: ".", search: (prev) => searchFor({ kind: "area", areaId: made.value.id, descendants: false }, prev) });
        return;
      }
      const payload: MessageInitShape<typeof RecordSchema>["payload"] =
        kind === "outcome"
          ? { case: "outcome", value: { desiredCondition: extra } }
          : kind === "inquiry"
            ? { case: "inquiry", value: { question: extra } }
            : kind === "strategy"
              ? { case: "strategy", value: { approach: extra } }
              : kind === "commitment"
                ? { case: "commitment", value: { targetId: text("target"), scope: extra } }
                : kind === "interest"
                  ? { case: "interest", value: {} }
                  : { case: "possibility", value: {} };
      const res = await createRecord.mutateAsync({
        idempotencyKey: key,
        mutation: { record: { title, areaIds: scope.kind === "area" ? [scope.areaId] : [], payload } },
      });
      const made = res.result?.resources[0]?.resource?.resource;
      await queryClient.invalidateQueries();
      announce(`Created the ${kind} ${title}.`);
      dialog.current?.close();
      if (made?.case === "record") void navigate({ to: ".", resetScroll: false, search: (prev) => ({ ...prev, record: made.value.id }) });
    } catch (err) {
      const e = ConnectError.from(err);
      setError({ message: e.rawMessage, unconfirmed: unconfirmed(e) });
    }
  };

  return (
    <dialog
      ref={dialog}
      aria-labelledby={`${formId}-title`}
      onClose={closed}
      onCancel={(e) => {
        // Escape while a request is in flight would leave its answer
        // nowhere to go.
        if (pending) e.preventDefault();
      }}
    >
      <form
        className="dialog-form"
        onSubmit={(e) => {
          e.preventDefault();
          void submit(new FormData(e.currentTarget));
        }}
      >
        <h2 id={`${formId}-title`}>New {spec?.label.toLowerCase()}</h2>
        <div className="field">
          <label htmlFor={`${formId}-kind`}>Kind</label>
          <select
            id={`${formId}-kind`}
            className="input"
            value={kind}
            onChange={(e) => {
              setKind(e.target.value as CreateKind);
              setKey(newKey());
              setError(null);
            }}
          >
            {kinds.map((k) => (
              <option key={k.kind} value={k.kind}>
                {k.label}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor={`${formId}-title-input`}>{kind === "area" ? "Name" : "Title"}</label>
          <input id={`${formId}-title-input`} name="title" className="input" required autoFocus onChange={edited} />
        </div>
        {kind === "commitment" ? <TargetPicker id={`${formId}-target`} /> : null}
        {spec?.field ? (
          <div className="field">
            <label htmlFor={`${formId}-extra`}>{spec.field.label}</label>
            <textarea id={`${formId}-extra`} name={spec.field.name} className="input" required onChange={edited} />
          </div>
        ) : null}
        <p className="muted" style={{ fontSize: "var(--text-sm)" }}>
          {kind === "area"
            ? scope.kind === "area"
              ? "Created inside the selected area."
              : "Created as a top-level area."
            : scope.kind === "area"
              ? "Created in the selected area, in its kind's initial state."
              : "Created unassigned, in its kind's initial state."}
        </p>
        {error ? (
          <p className="error-text" role="alert">
            {error.unconfirmed
              ? `Could not confirm it was saved: ${error.message}. Create again to retry the same request, which is never saved twice; an edit makes it a new request, which could add a second if the first was saved.`
              : `Not saved: ${error.message}`}
          </p>
        ) : null}
        <div className="dialog-actions">
          <button type="button" className="button" disabled={pending} onClick={() => dialog.current?.close()}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={pending}>
            {pending ? "Saving…" : "Create"}
          </button>
        </div>
      </form>
    </dialog>
  );
}

/** TargetPicker chooses what a new commitment invests in. */
function TargetPicker({ id }: { id: string }) {
  const records = useQuery(HorizonService.method.listRecords, {
    kinds: [RecordKind.OUTCOME, RecordKind.STRATEGY, RecordKind.INQUIRY, RecordKind.POSSIBILITY, RecordKind.INTEREST],
    pageSize: 200,
  });
  return (
    <div className="field">
      <label htmlFor={id}>Target</label>
      <select id={id} name="target" className="input" required defaultValue="">
        <option value="" disabled>
          {records.isPending ? "Loading…" : "Choose what it invests in"}
        </option>
        {records.data?.records.map((r) => (
          <option key={r.id} value={r.id}>
            {r.title}
          </option>
        ))}
      </select>
    </div>
  );
}
