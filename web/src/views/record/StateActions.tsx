import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";

import { create } from "@bufbuild/protobuf";

import {
  ActorKind,
  AuthorityKind,
  PossibilityState,
  RecordKind,
  RecordStateSchema,
  type Record as RecordMessage,
  type RecordState,
} from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { kindOf, stateOf } from "../../lib/format";
import { stateNames } from "../../lib/states";
import { announce } from "../../shell/announce";
import { Select, TextArea, TextField } from "./fields";
import { decisionMutation, DecisionFields, SupersedeStrategy, type DecisionNote } from "./SupersedeStrategy";

/**
 * adoptedState is the adopted state of a possibility. Adopting one already
 * adopted adds targets; the contract has no way yet to remove one.
 */
export function adoptedState(): RecordState {
  return create(RecordStateSchema, { state: { case: "possibility", value: PossibilityState.ADOPTED } });
}

/** stateName is a RecordState's state, by its short name. */
export function stateName(s: RecordState): string {
  const v = s.state.value;
  if (s.state.case === undefined || v === undefined) return "";
  return stateNames[s.state.case]?.[v] ?? "";
}

/** phrases name a move to a state, around the kind's name. */
const phrases: Record<string, (kind: string) => string> = {
  active: (k) => `Make ${k} active`,
  dormant: (k) => `Set ${k} dormant`,
  retired: (k) => `Retire ${k}`,
  open: (k) => `Open ${k}`,
  paused: (k) => `Pause ${k}`,
  answered: (k) => `Mark ${k} answered`,
  closed: (k) => `Close ${k}`,
  set_aside: (k) => `Set ${k} aside`,
  adopted: (k) => `Adopt ${k}`,
  rejected: (k) => `Reject ${k}`,
  proposed: (k) => `Return ${k} to proposed`,
  pursuing: (k) => `Pursue ${k}`,
  achieved: (k) => `Mark ${k} achieved`,
  selected: (k) => `Select ${k}`,
  superseded: (k) => `Mark ${k} superseded`,
  fulfilled: (k) => `Mark ${k} fulfilled`,
  withdrawn: (k) => `Withdraw ${k}`,
};

const closedStates = ["retired", "answered", "closed", "adopted", "rejected", "achieved", "superseded"];

/** actionLabel names a transition the way a person asks for it. */
export function actionLabel(kind: string, from: string, to: string): string {
  if (closedStates.includes(from) && ["open", "active", "dormant", "pursuing", "proposed", "paused"].includes(to)) {
    return kind === "possibility" ? `Reconsider ${kind}` : `Reopen ${kind} as ${to.replaceAll("_", " ")}`;
  }
  if (kind === "commitment" && from === "paused" && to === "active") return "Resume commitment";
  if (kind === "commitment" && from === "proposed" && to === "active") return "Activate commitment";
  return phrases[to]?.(kind) ?? `Move ${kind} to ${to.replaceAll("_", " ")}`;
}

/**
 * StateActions offers exactly the moves the server says the record can
 * make, plus archive or restore. Each asks before it acts, says that the
 * change touches no related record, and explains a refusal without losing
 * what was typed (docs/ux.md §5).
 */
export function StateActions({ record, next }: { record: RecordMessage; next: RecordState[] }) {
  const [chosen, setChosen] = useState<RecordState | null>(null);
  const kind = kindOf(record);
  const from = stateOf(record).replaceAll(" ", "_");
  return (
    <div className="actions-row" role="group" aria-label="State">
      {next.map((s) => {
        const to = stateName(s);
        return (
          <button
            key={to}
            type="button"
            className="button"
            onClick={() => {
              setChosen(s);
            }}
          >
            {actionLabel(kind, from, to)}
            {to === "adopted" || (kind === "commitment" && from === "proposed" && to === "active") || (kind === "strategy" && to === "superseded") ? "…" : ""}
          </button>
        );
      })}
      {record.payload.case === "possibility" && from === "adopted" ? (
        <button
          type="button"
          className="button"
          onClick={() => {
            setChosen(adoptedState());
          }}
        >
          Add what it became…
        </button>
      ) : null}
      <ArchiveAction record={record} />
      {chosen && kind === "strategy" && stateName(chosen) === "superseded" ? (
        <SupersedeStrategy
          record={record}
          onClose={() => {
            setChosen(null);
          }}
        />
      ) : chosen ? (
        <TransitionDialog
          record={record}
          to={chosen}
          onClose={() => {
            setChosen(null);
          }}
        />
      ) : null}
    </div>
  );
}

function ArchiveAction({ record }: { record: RecordMessage }) {
  const queryClient = useQueryClient();
  const archive = useMutation(HorizonService.method.archiveRecord);
  const restore = useMutation(HorizonService.method.restoreRecord);
  const [failure, setFailure] = useState<Failure | null>(null);
  const act = async () => {
    setFailure(null);
    const mutation = { recordId: record.id, expectedRevision: record.meta?.revision ?? 0n };
    try {
      if (record.archived) await restore.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation });
      else await archive.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation });
      announce(record.archived ? `Restored ${record.title}.` : `Archived ${record.title}.`);
      await queryClient.invalidateQueries();
    } catch (err) {
      setFailure(failureOf(err));
    }
  };
  return (
    <>
      <button type="button" className="button" disabled={archive.isPending || restore.isPending} onClick={() => void act()}>
        {record.archived ? "Restore" : "Archive"}
      </button>
      {failure ? (
        <p className="error-text" role="alert">
          {failure.conflict ? "It changed since this was shown; the current version is loading. " : ""}
          {failure.message}
        </p>
      ) : null}
    </>
  );
}

/** NewTarget is a record adopting creates, when it does not exist yet: only its kind's required content. */
interface NewTarget {
  kind: "" | "outcome" | "inquiry" | "strategy";
  title: string;
  /** detail is the desired condition, question, or approach. */
  detail: string;
  sameAreas: boolean;
}

const detailLabel: Record<Exclude<NewTarget["kind"], "">, string> = {
  outcome: "Desired condition",
  inquiry: "Question",
  strategy: "Approach",
};

/** newRecord is a NewTarget as the record a CreateRecord mutation carries. */
function newRecord(t: NewTarget, areaIds: string[]) {
  const base = { title: t.title.trim(), areaIds: t.sameAreas ? areaIds : [] };
  switch (t.kind) {
    case "outcome":
      return { ...base, payload: { case: "outcome" as const, value: { desiredCondition: t.detail.trim() } } };
    case "inquiry":
      return { ...base, payload: { case: "inquiry" as const, value: { question: t.detail.trim() } } };
    default:
      return { ...base, payload: { case: "strategy" as const, value: { approach: t.detail.trim() } } };
  }
}

/**
 * TransitionDialog makes one state change, asking only what it needs:
 * activating a commitment asks who decided and on what authority; adopting
 * a possibility asks what it becomes, existing records or a new one, which
 * is created and adopted in one ChangeSet so neither happens alone.
 */
export function TransitionDialog({ record, to, onClose }: { record: RecordMessage; to: RecordState; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const invoker = useRef<Element | null>(document.activeElement);
  const id = useId();
  const queryClient = useQueryClient();
  const kind = kindOf(record);
  const from = stateOf(record).replaceAll(" ", "_");
  const target = stateName(to);
  const label = from === "adopted" && target === "adopted" ? "Add what it became" : actionLabel(kind, from, target);
  const activating = kind === "commitment" && from === "proposed" && target === "active";
  const adopting = target === "adopted";
  // Selecting a strategy records an approach preference; the decision
  // behind it can be recorded in the same ChangeSet.
  const selecting = kind === "strategy" && target === "selected";
  const [note, setNote] = useState<DecisionNote>({ choice: `Select ${record.title}`, rationale: "", maker: "" });
  const transition = useMutation(HorizonService.method.transitionRecord);
  const adopt = useMutation(HorizonService.method.adoptPossibility);
  const apply = useMutation(HorizonService.method.applyChangeSet);
  const pending = transition.isPending || adopt.isPending || apply.isPending;
  const [fresh, setFresh] = useState<NewTarget>({ kind: "", title: "", detail: "", sameAreas: true });
  const [reason, setReason] = useState("");
  const [maker, setMaker] = useState("");
  const [basisKind, setBasisKind] = useState<AuthorityKind>(AuthorityKind.DIRECT_DECISION);
  const [explanation, setExplanation] = useState("");
  const [decisionId, setDecisionId] = useState("");
  // An activation rests on a basis: the person's own decision, recorded in
  // the same ChangeSet, or a decision or reference already recorded.
  const [own, setOwn] = useState(true);
  const [ownChoice, setOwnChoice] = useState(`Activate ${record.title}`);
  const [ownRationale, setOwnRationale] = useState("");
  const [refIds, setRefIds] = useState<string[]>([]);
  const [targets, setTargets] = useState<string[]>([]);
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

  const decisions = useQuery(HorizonService.method.listDecisions, { pageSize: 200 }, { enabled: activating });
  const references = useQuery(HorizonService.method.listReferences, { pageSize: 200 }, { enabled: activating && !own });
  const candidates = useQuery(
    HorizonService.method.listRecords,
    { kinds: [RecordKind.INQUIRY, RecordKind.OUTCOME, RecordKind.STRATEGY], pageSize: 200 },
    { enabled: adopting },
  );

  const submit = async () => {
    setFailure(null);
    const expectedRevision = record.meta?.revision ?? 0n;
    try {
      if (adopting && fresh.kind !== "") {
        if (!fresh.title.trim() || !fresh.detail.trim()) {
          setFailure({ message: `A new ${fresh.kind} needs a title and its ${detailLabel[fresh.kind].toLowerCase()}.`, reason: "", allowed: [], affected: [], unconfirmed: false, conflict: false });
          return;
        }
        await apply.mutateAsync({
          idempotencyKey: key,
          mutations: [
            { operation: { case: "createRecord", value: { alias: "became", record: newRecord(fresh, record.areaIds) } } },
            { operation: { case: "adoptPossibility", value: { possibilityId: record.id, expectedRevision, targetIds: [...targets, "became"], reason } } },
          ],
        });
      } else if (selecting && decisionMutation(note, [record.id]).length > 0) {
        await apply.mutateAsync({
          idempotencyKey: key,
          mutations: [
            { operation: { case: "transitionRecord", value: { recordId: record.id, expectedRevision, to, reason } } },
            ...decisionMutation(note, [record.id]),
          ],
        });
      } else if (activating) {
        const refuse = (message: string) => {
          setFailure({ message, reason: "", allowed: [], affected: [], unconfirmed: false, conflict: false });
        };
        if (!maker.trim() || !explanation.trim()) {
          refuse("Say who decided, and why the investment is authorized.");
          return;
        }
        if (own ? !ownChoice.trim() : !decisionId && refIds.length === 0) {
          refuse(own ? "Your decision needs its choice." : "An activation rests on a basis: record your decision here, or cite a recorded decision or reference.");
          return;
        }
        const decisionMaker = { name: maker.trim(), kind: ActorKind.PERSON };
        const basis = (ids: string[]) => ({ kind: basisKind, explanation, decisionIds: ids, referenceIds: own ? [] : refIds });
        await apply.mutateAsync({
          idempotencyKey: key,
          mutations: [
            ...(own
              ? [
                  {
                    operation: {
                      case: "recordDecision" as const,
                      value: { alias: "basis", decision: { choice: ownChoice.trim(), rationale: ownRationale, affectedRecordIds: [record.id], decisionMaker } },
                    },
                  },
                ]
              : []),
            {
              operation: {
                case: "transitionRecord" as const,
                value: { recordId: record.id, expectedRevision, to, reason, decisionMaker, authorityBasis: basis(own ? ["basis"] : decisionId ? [decisionId] : []) },
              },
            },
          ],
        });
      } else if (adopting) {
        await adopt.mutateAsync({ idempotencyKey: key, mutation: { possibilityId: record.id, expectedRevision, targetIds: targets, reason } });
      } else {
        await transition.mutateAsync({
          idempotencyKey: key,
          mutation: {
            recordId: record.id,
            expectedRevision,
            to,
            reason,
          },
        });
      }
      announce(adopting && fresh.kind !== "" ? `${label}: done. It became the new ${fresh.kind} ${fresh.title.trim()}, listed under Became.` : `${label}: done.`);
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
        if (pending) e.preventDefault();
      }}
    >
      <form
        className="dialog-form"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <h2 id={`${id}-title`}>{label}</h2>
        <p className="muted">
          This moves “{record.title}” from {from.replaceAll("_", " ")} to {target.replaceAll("_", " ")}. Nothing related changes: no other record, assessment, or commitment moves with it.
        </p>
        {activating ? (
          <>
            <TextField label="Decided by" required value={maker} error={failure?.field?.endsWith("decision_maker") ? failure.message : undefined} onChange={(v) => { setMaker(v); edited(); }} />
            <Select
              label="Authority"
              value={basisKind}
              options={[
                { value: AuthorityKind.DIRECT_DECISION, label: "a direct decision" },
                { value: AuthorityKind.EXISTING_DELEGATION, label: "an existing delegation" },
              ]}
              onChange={(v) => {
                setBasisKind(v);
                edited();
              }}
            />
            <fieldset className="choice">
              <legend>What it rests on</legend>
              <label className="toggle">
                <input type="radio" name={`${id}-basis`} checked={own} onChange={() => { setOwn(true); edited(); }} />
                My decision, recorded now with the activation
              </label>
              <label className="toggle">
                <input type="radio" name={`${id}-basis`} checked={!own} onChange={() => { setOwn(false); edited(); }} />
                A decision or reference already recorded
              </label>
            </fieldset>
            {own ? (
              <>
                <TextField label="The decision" required value={ownChoice} onChange={(v) => { setOwnChoice(v); edited(); }} />
                <TextArea label="Its rationale" value={ownRationale} onChange={(v) => { setOwnRationale(v); edited(); }} />
              </>
            ) : (
              <>
                <Select
                  label="A recorded decision"
                  value={decisionId}
                  options={[{ value: "", label: "None" }, ...(decisions.data?.decisions.map((d) => ({ value: d.id, label: d.choice })) ?? [])]}
                  error={failure?.field?.includes("authority_basis") ? failure.message : undefined}
                  onChange={(v) => {
                    setDecisionId(v);
                    edited();
                  }}
                />
                <fieldset className="list-field">
                  <legend>Recorded references</legend>
                  {references.data?.references.length === 0 ? <p className="muted">No reference is recorded.</p> : null}
                  <div className="checklist">
                    {references.data?.references.map((r) => (
                      <label key={r.id} className="toggle">
                        <input
                          type="checkbox"
                          checked={refIds.includes(r.id)}
                          onChange={(e) => {
                            setRefIds(e.target.checked ? [...refIds, r.id] : refIds.filter((x) => x !== r.id));
                            edited();
                          }}
                        />
                        {r.label || r.uri}
                      </label>
                    ))}
                  </div>
                </fieldset>
              </>
            )}
            <TextArea label="Why this is authorized" required value={explanation} onChange={(v) => { setExplanation(v); edited(); }} />
          </>
        ) : null}
        {adopting ? (
          <fieldset className="list-field">
            {record.payload.case === "possibility" && record.payload.value.adoptionTargetIds.length > 0 ? (
              <p className="muted">It became {record.payload.value.adoptionTargetIds.length} record{record.payload.value.adoptionTargetIds.length === 1 ? "" : "s"} already; adopting again adds to them.</p>
            ) : null}
            <legend>What it becomes</legend>
            {candidates.data?.records.length === 0 ? <p className="muted">No inquiry, outcome, or strategy to adopt it as yet.</p> : null}
            <div className="checklist">
              {candidates.data?.records.map((r) => (
                <label key={r.id} className="toggle">
                  <input
                    type="checkbox"
                    checked={targets.includes(r.id)}
                    onChange={(e) => {
                      setTargets(e.target.checked ? [...targets, r.id] : targets.filter((t) => t !== r.id));
                      edited();
                    }}
                  />
                  {r.title} <span className="muted">{kindOf(r)}</span>
                </label>
              ))}
            </div>
            <Select
              label="Or create a new record for it to become"
              value={fresh.kind}
              options={[
                { value: "", label: "Nothing new" },
                { value: "outcome", label: "A new outcome" },
                { value: "inquiry", label: "A new inquiry" },
                { value: "strategy", label: "A new strategy" },
              ]}
              onChange={(v) => {
                setFresh({ ...fresh, kind: v });
                edited();
              }}
            />
            {fresh.kind !== "" ? (
              <>
                <TextField label={`Title of the new ${fresh.kind}`} required value={fresh.title} onChange={(v) => { setFresh({ ...fresh, title: v }); edited(); }} />
                <TextArea label={detailLabel[fresh.kind]} required value={fresh.detail} onChange={(v) => { setFresh({ ...fresh, detail: v }); edited(); }} />
                {record.areaIds.length > 0 ? (
                <label className="toggle">
                  <input
                    type="checkbox"
                    checked={fresh.sameAreas}
                    onChange={(e) => {
                      setFresh({ ...fresh, sameAreas: e.target.checked });
                      edited();
                    }}
                  />
                  In the same areas as the possibility
                </label>
                ) : null}
                <p className="field-hint">The new {fresh.kind} is created and the possibility adopted in one change: both happen, or neither. The possibility keeps its identity and history.</p>
              </>
            ) : null}
          </fieldset>
        ) : null}
        <TextArea label="Reason" hint="Optional; kept with the change in history." value={reason} onChange={(v) => { setReason(v); edited(); }} />
        {selecting ? (
          <DecisionFields
            note={note}
            onChange={(n) => {
              setNote(n);
              edited();
            }}
            intro="Selecting records a preference for this approach; it allocates nothing and changes no outcome."
          />
        ) : null}
        {failure ? (
          <p className="error-text" role="alert">
            {failure.conflict
              ? `It changed since you opened this (now revision ${String(failure.currentRevision ?? "")}); look at the current version before trying again.`
              : failure.unconfirmed
                ? `Could not confirm it happened: ${failure.message}. Trying again sends the same request, which never applies twice.`
                : `Not done: ${failure.message}`}
            {failure.allowed.length > 0 ? ` From here it can move to: ${failure.allowed.join(", ")}.` : ""}
          </p>
        ) : null}
        <div className="dialog-actions">
          <button type="button" className="button" disabled={pending} onClick={() => dialog.current?.close()}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={pending}>
            {pending ? "Working…" : label}
          </button>
        </div>
      </form>
    </dialog>
  );
}
