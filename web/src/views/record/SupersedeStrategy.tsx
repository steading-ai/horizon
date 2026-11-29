import { create } from "@bufbuild/protobuf";
import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";

import { ActorKind, RecordStateSchema, RelationKind, ResourceType, StrategyState, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { announce } from "../../shell/announce";
import { TextArea, TextField } from "./fields";
import { useRelations } from "./Relations";
import { RecordTitle } from "./useRecord";

/** DecisionNote is an optional decision recorded with a change: its choice, why, and who made it. */
export interface DecisionNote {
  choice: string;
  rationale: string;
  maker: string;
}

/** decisionMutation is a decision about some records, or nothing when the person gave no reason and no maker. */
export function decisionMutation(note: DecisionNote, affected: string[]) {
  if (!note.rationale.trim() && !note.maker.trim()) return [];
  return [
    {
      operation: {
        case: "recordDecision" as const,
        value: {
          decision: {
            choice: note.choice.trim(),
            rationale: note.rationale,
            affectedRecordIds: affected,
            ...(note.maker.trim() ? { decisionMaker: { name: note.maker.trim(), kind: ActorKind.PERSON } } : {}),
          },
        },
      },
    },
  ];
}

/** DecisionFields asks for the optional decision that records why a change was made. */
export function DecisionFields({ note, onChange, intro }: { note: DecisionNote; onChange: (n: DecisionNote) => void; intro: string }) {
  return (
    <fieldset className="list-field">
      <legend>The decision (optional)</legend>
      <p className="field-hint">{intro} Give a rationale or a decision-maker and the decision is recorded with the change; leave both empty and only the change is made.</p>
      <TextField label="Choice" value={note.choice} onChange={(v) => { onChange({ ...note, choice: v }); }} />
      <TextArea label="Rationale" value={note.rationale} onChange={(v) => { onChange({ ...note, rationale: v }); }} />
      <TextField label="Decided by" value={note.maker} onChange={(v) => { onChange({ ...note, maker: v }); }} />
    </fieldset>
  );
}

/**
 * SupersedeStrategy replaces a strategy with a new one in one ChangeSet:
 * the replacement, its supersedes relation to the old one, the outcomes it
 * advances if the person keeps them, the old one's move to superseded, and
 * the decision if given. Nothing else changes: no outcome's state and no
 * commitment (docs/domain-model.md §4, docs/ux.md §4).
 */
export function SupersedeStrategy({ record, onClose }: { record: RecordMessage; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const invoker = useRef<Element | null>(document.activeElement);
  const id = useId();
  const queryClient = useQueryClient();
  const apply = useMutation(HorizonService.method.applyChangeSet);
  const relations = useRelations(record.id);
  const advanced = (relations.data?.relations ?? [])
    .filter((r) => !r.removed && r.kind === RelationKind.ADVANCES && r.source?.id === record.id && r.target)
    .map((r) => r.target?.id ?? "");
  // Checked against the revision it opened on, so a change since is caught.
  const [revision] = useState(() => record.meta?.revision ?? 0n);
  const [title, setTitle] = useState("");
  const [approach, setApproach] = useState("");
  const [keep, setKeep] = useState(true);
  const [reason, setReason] = useState("");
  const [note, setNote] = useState<DecisionNote>({ choice: `Supersede ${record.title}`, rationale: "", maker: "" });
  const [failure, setFailure] = useState<Failure | null>(null);
  const [key, setKey] = useState(() => crypto.randomUUID());

  useEffect(() => {
    const d = dialog.current;
    if (d && !d.open) d.showModal();
  }, []);
  const edited = () => {
    if (failure) {
      setFailure(null);
      setKey(crypto.randomUUID());
    }
  };
  const closed = () => {
    onClose();
    const back = invoker.current;
    requestAnimationFrame(() => {
      if (back instanceof HTMLElement && back.isConnected) back.focus();
      else document.getElementById("record-title")?.focus();
    });
  };

  const submit = async () => {
    if (!title.trim() || !approach.trim()) {
      setFailure({ message: "The replacement needs a title and an approach.", reason: "", allowed: [], affected: [], unconfirmed: false, conflict: false });
      return;
    }
    setFailure(null);
    const replacement = { type: ResourceType.RECORD, id: "replacement" };
    try {
      await apply.mutateAsync({
        idempotencyKey: key,
        rationale: reason,
        mutations: [
          {
            operation: {
              case: "createRecord",
              value: { alias: "replacement", record: { title: title.trim(), areaIds: record.areaIds, payload: { case: "strategy", value: { approach: approach.trim() } } } },
            },
          },
          {
            operation: {
              case: "createRelation",
              value: { relation: { kind: RelationKind.SUPERSEDES, source: replacement, target: { type: ResourceType.RECORD, id: record.id }, rationale: reason } },
            },
          },
          ...(keep
            ? advanced.map((outcome) => ({
                operation: {
                  case: "createRelation" as const,
                  value: { relation: { kind: RelationKind.ADVANCES, source: replacement, target: { type: ResourceType.RECORD, id: outcome } } },
                },
              }))
            : []),
          {
            operation: {
              case: "transitionRecord",
              value: {
                recordId: record.id,
                expectedRevision: revision,
                to: create(RecordStateSchema, { state: { case: "strategy", value: StrategyState.SUPERSEDED } }),
                reason,
              },
            },
          },
          ...decisionMutation(note, [record.id, "replacement"]),
        ],
      });
      announce(`Superseded ${record.title} with ${title.trim()}. No outcome or commitment changed.`);
      await queryClient.invalidateQueries();
      dialog.current?.close();
    } catch (err) {
      const f = failureOf(err);
      setFailure(f);
      if (f.conflict) await queryClient.invalidateQueries();
    }
  };

  return (
    <dialog
      ref={dialog}
      aria-labelledby={`${id}-title`}
      onClose={closed}
      onCancel={(e) => {
        if (apply.isPending) e.preventDefault();
      }}
    >
      <form
        method="dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <h2 id={`${id}-title`}>Supersede {record.title}</h2>
        <p className="muted">
          A new strategy replaces this one, linked by a supersedes relation. This one stays readable, as superseded. No outcome&apos;s state and no commitment
          changes.
        </p>
        <TextField label="Replacement title" required value={title} onChange={(v) => { setTitle(v); edited(); }} />
        <TextArea label="Its approach" required value={approach} onChange={(v) => { setApproach(v); edited(); }} />
        {advanced.length > 0 ? (
          <label className="toggle">
            <input
              type="checkbox"
              checked={keep}
              onChange={(e) => {
                setKeep(e.target.checked);
                edited();
              }}
            />
            <span>
              It advances the same outcomes:{" "}
              {advanced.map((o, i) => (
                <span key={o}>
                  {i > 0 ? "; " : ""}
                  <RecordTitle id={o} />
                </span>
              ))}
            </span>
          </label>
        ) : null}
        <TextArea label="Reason" hint="Optional; kept with the change in history." value={reason} onChange={(v) => { setReason(v); edited(); }} />
        <DecisionFields
          note={note}
          onChange={(n) => {
            setNote(n);
            edited();
          }}
          intro="It concerns both strategies."
        />
        {failure ? (
          <p className="error-text" role="alert">
            {failure.conflict
              ? `It changed since you opened this, so nothing was applied. What you entered is kept; close this to see the current version, then supersede it again.`
              : `Not done: ${failure.message}`}
          </p>
        ) : null}
        <div className="dialog-actions">
          <button type="button" className="button" disabled={apply.isPending} onClick={() => dialog.current?.close()}>
            Cancel
          </button>
          {/* Its outcomes are read first, so keeping them is never silently empty. */}
          <button type="submit" className="button primary" disabled={apply.isPending || !relations.data}>
            {apply.isPending ? "Working…" : relations.data ? "Supersede strategy" : "Reading its outcomes…"}
          </button>
        </div>
      </form>
    </dialog>
  );
}
