import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";

import { RecordStateSchema, RelationKind, ResourceType, StrategyState, UnitSchema, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService, PlacementSource, RoadmapEntrySchema } from "../../gen/horizon/v1/service_pb";
import { SetPlanningPlacementMutationSchema, type MutationSchema } from "../../gen/horizon/v1/mutations_pb";
import type { Roadmap } from "../../lib/direction";
import { failureOf, type Failure } from "../../lib/errors";
import { defaultHorizons, horizonOf, placementChange } from "../../lib/roadmap";
import { scopeOf, type Scope } from "../../lib/scope";
import { announce } from "../../shell/announce";
import { useAreas } from "../../shell/areas";
import { useShellSearch } from "../../shell/search";
import { useWholeRoadmap } from "../roadmap/useRoadmap";
import { Editor } from "./Editor";
import { Select, TextArea, TextField } from "./fields";
import { conflicts, draftOf, fieldValue, patchOf, rebase, validate, type Draft, type Path } from "./model";
import { useAdvancing } from "./OutcomeStrategies";
import { decisionMutation, DecisionFields, type DecisionNote } from "./SupersedeStrategy";

/** PlacementPin is a scope's own placement as pinned, or null when the scope had none. */
type PlacementPin = { id: string; revision: bigint } | null;

/** Pinned are the revisions the change is checked against: those read when it opened, until the person chooses newer ones. */
interface Pinned {
  outcome: RecordMessage;
  strategies: Map<string, bigint>;
  placements: Map<string, PlacementPin>;
}

const keepHorizon = "\u0000keep";
const unscheduled = "\u0000none";

/** A roadmap scope the dialog can place the outcome on. */
interface PlacementScope {
  key: string;
  scope: Scope;
  label: string;
  roadmap: { data: Roadmap | undefined; isError: boolean; error: Error | null };
}

/** readable is a draft's value as a person reads it: text as it is, criteria by their descriptions, nothing as "none". */
function readable(v: unknown): string {
  if (v === undefined || v === null || v === "") return "none";
  if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") return String(v);
  if (Array.isArray(v)) {
    const items: unknown[] = v;
    return items.length === 0 ? "none" : items.map((x) => (x && typeof x === "object" && "description" in x ? String(x.description) : readable(x))).join("; ");
  }
  return JSON.stringify(v);
}

/** stale reports whether a refusal means something changed meanwhile: a revision, or a placement made or removed. */
function stale(f: Failure): boolean {
  return f.conflict || f.reason === "duplicate_placement" || f.reason === "not_found";
}

/**
 * ChangeDirection changes an outcome's direction as one intended change:
 * its own fields, criteria included, where a criterion whose meaning
 * changes gets a new ID; the decision and its rationale; optionally a
 * selected strategy superseded by a new one; and optionally its placement
 * on the global roadmap and on the area in view. Everything goes in one
 * ChangeSet, checked against the revisions pinned when the dialog opened,
 * so a stale one anywhere applies nothing. The person's choices stay, and
 * applying them to the current versions keeps what others changed in the
 * meantime, asking first where both changed the same field
 * (docs/acceptance.md AC05).
 */
export function ChangeDirection({ record, onClose }: { record: RecordMessage; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const invoker = useRef<Element | null>(document.activeElement);
  const id = useId();
  const queryClient = useQueryClient();
  const fetching = useIsFetching();
  const apply = useMutation(HorizonService.method.applyChangeSet);
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  const most = caps.data?.limits?.maxPageSize;
  const viewScope = scopeOf(useShellSearch());
  const areas = useAreas();
  const globalRoadmap = useWholeRoadmap({ kind: "global" }, most, true);
  const areaRoadmap = useWholeRoadmap(viewScope, most, viewScope.kind === "area");
  const scopes: PlacementScope[] = [
    { key: "global", scope: { kind: "global" }, label: "the global roadmap", roadmap: globalRoadmap },
    ...(viewScope.kind === "area"
      ? [
          {
            key: `area:${viewScope.areaId}`,
            scope: viewScope,
            label: `the ${areas.entries?.find((e) => e.area?.id === viewScope.areaId)?.area?.name ?? "area"} roadmap`,
            roadmap: areaRoadmap,
          },
        ]
      : []),
  ];
  const { strategies, error: strategiesError } = useAdvancing(record.id);
  const entryIn = (s: PlacementScope) => s.roadmap.data?.entries.find((e) => e.subject?.id === record.id);

  const [base, setBase] = useState<Draft>(() => draftOf(record));
  const [draft, setDraft] = useState<Draft>(base);
  const [note, setNote] = useState<DecisionNote>({ choice: `Change the direction of ${record.title}`, rationale: "", maker: "" });
  const [replace, setReplace] = useState("");
  const [title, setTitle] = useState("");
  const [approach, setApproach] = useState("");
  const [horizons, setHorizons] = useState<Record<string, string>>({});
  const [pinned, setPinned] = useState<Pinned | null>(null);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [isStale, setIsStale] = useState(false);
  const [overlap, setOverlap] = useState<Path[]>([]);
  const [key, setKey] = useState(() => crypto.randomUUID());

  const pinNow = (): Pinned => ({
    outcome: record,
    strategies: new Map((strategies ?? []).map((s) => [s.id, s.meta?.revision ?? 0n])),
    placements: new Map(
      scopes.map((s) => {
        const e = entryIn(s);
        return [s.key, e && e.source === PlacementSource.EXACT && e.placement ? { id: e.placement.id, revision: e.placement.meta?.revision ?? 0n } : null];
      }),
    ),
  });
  const ready = (strategies !== undefined || strategiesError !== null) && scopes.every((s) => s.roadmap.data !== undefined || s.roadmap.isError);
  // Pinned once, as soon as what it reads has arrived: React's pattern for
  // state adjusted while rendering, not an effect.
  if (ready && pinned === null) setPinned(pinNow());

  useEffect(() => {
    const d = dialog.current;
    if (d && !d.open) d.showModal();
  }, []);
  // An edit clears a refusal, except a stale one: that waits for the
  // person to choose to apply their changes to the current versions.
  const edited = () => {
    if (failure && !isStale) {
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

  const selected = (strategies ?? []).filter((s) => s.payload.case === "strategy" && s.payload.value.state === StrategyState.SELECTED);
  const labels = [
    ...new Set([...defaultHorizons, ...scopes.flatMap((s) => s.roadmap.data?.entries.map(horizonOf).filter((h): h is string => h !== undefined) ?? [])]),
  ];

  /** repin moves the change onto the current versions: their changes kept, the person's applied, asking where both changed a field. */
  const repin = (confirmed: boolean) => {
    const theirs = draftOf(record);
    const both = conflicts(base, draft, theirs);
    if (both.length > 0 && !confirmed) {
      setOverlap(both);
      return;
    }
    setDraft(rebase(base, draft, theirs));
    setBase(theirs);
    setPinned(pinNow());
    setOverlap([]);
    setIsStale(false);
    setFailure(null);
    setKey(crypto.randomUUID());
  };

  const refuse = (message: string) => {
    setFailure({ message, reason: "", allowed: [], affected: [], unconfirmed: false, conflict: false });
  };

  const submit = async () => {
    if (!pinned || isStale) return;
    const first = Object.values(validate(draft))[0];
    if (first) {
      refuse(first);
      return;
    }
    const old = selected.find((s) => s.id === replace);
    if (replace && !old) {
      refuse("The strategy chosen to supersede is no longer selected, so it cannot be superseded here. Choose again, or keep the strategies as they are.");
      return;
    }
    if (old && (!title.trim() || !approach.trim())) {
      refuse("The replacement strategy needs a title and an approach.");
      return;
    }
    // What the person changed, applied to the outcome as pinned.
    const p = patchOf(pinned.outcome, base, draft);
    const replacement = { type: ResourceType.RECORD, id: "replacement" };
    // Each placement as pinned: edited under the revision pinned, or
    // created if the scope had none, so a change since is caught.
    const placements = scopes.flatMap((s) => {
      const choice = horizons[s.key] ?? keepHorizon;
      // An area's roadmap holds only its members; there is nothing to place there otherwise.
      if (choice === keepHorizon || (s.scope.kind === "area" && !entryIn(s))) return [];
      const pin = pinned.placements.get(s.key) ?? null;
      const m = placementChange(entryIn(s) ?? create(RoadmapEntrySchema, { subject: record }), s.scope, { horizon: choice === unscheduled ? null : choice });
      const placement = create(SetPlanningPlacementMutationSchema, m);
      placement.precondition = pin ? { case: "expectedRevision", value: pin.revision } : { case: "createIfAbsent", value: create(UnitSchema) };
      return [{ operation: { case: "setPlanningPlacement" as const, value: placement } }];
    });
    const mutations: MessageInitShape<typeof MutationSchema>[] = [
      ...(p
        ? [
            {
              operation: {
                case: "updateRecord" as const,
                value: {
                  recordId: record.id,
                  expectedRevision: pinned.outcome.meta?.revision ?? 0n,
                  patch: p.patch,
                  updateMask: { paths: p.update },
                  ...(p.clear.length > 0 ? { clearMask: { paths: p.clear } } : {}),
                },
              },
            },
          ]
        : []),
      ...(old
        ? [
            {
              operation: {
                case: "createRecord" as const,
                value: { alias: "replacement", record: { title: title.trim(), areaIds: old.areaIds, payload: { case: "strategy" as const, value: { approach: approach.trim() } } } },
              },
            },
            {
              operation: {
                case: "createRelation" as const,
                value: { relation: { kind: RelationKind.SUPERSEDES, source: replacement, target: { type: ResourceType.RECORD, id: old.id } } },
              },
            },
            {
              operation: {
                case: "createRelation" as const,
                value: { relation: { kind: RelationKind.ADVANCES, source: replacement, target: { type: ResourceType.RECORD, id: record.id } } },
              },
            },
            {
              operation: {
                case: "transitionRecord" as const,
                value: {
                  recordId: old.id,
                  expectedRevision: pinned.strategies.get(old.id) ?? old.meta?.revision ?? 0n,
                  to: create(RecordStateSchema, { state: { case: "strategy", value: StrategyState.SUPERSEDED } }),
                },
              },
            },
          ]
        : []),
      ...placements,
      ...decisionMutation(note, old ? [record.id, old.id, "replacement"] : [record.id]),
    ];
    if (mutations.length === 0) {
      dialog.current?.close();
      return;
    }
    setFailure(null);
    try {
      await apply.mutateAsync({ idempotencyKey: key, rationale: note.rationale, mutations });
      announce(`Changed the direction of ${draft.title}, in one change.`);
      await queryClient.invalidateQueries();
      dialog.current?.close();
    } catch (err) {
      const f = failureOf(err);
      if (stale(f)) {
        // Read the current versions before offering to move onto them.
        await queryClient.refetchQueries({ type: "active" });
        setIsStale(true);
      }
      setFailure(f);
    }
  };

  return (
    <dialog
      ref={dialog}
      className="wide"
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
        <h2 id={`${id}-title`}>Change direction: {record.title}</h2>
        <p className="muted">
          Everything here is one change: it all applies, or none of it does. A criterion whose meaning changes gets a new identity, so earlier assessments stay
          evidence about the old one. Commitments are not touched; revise them separately if the decision covers them.
        </p>
        <fieldset className="list-field">
          <legend>The outcome</legend>
          <Editor
            draft={draft}
            errors={{}}
            onChange={(d) => {
              setDraft(d);
              edited();
            }}
          />
        </fieldset>
        <fieldset className="list-field">
          <legend>A strategy (optional)</legend>
          {strategiesError ? <p className="error-text">The strategies could not be read: {strategiesError.message}</p> : null}
          {strategies && selected.length === 0 && !replace ? <p className="muted">No selected strategy advances this outcome.</p> : null}
          {selected.length > 0 || replace ? (
            <Select
              label="Supersede a selected strategy"
              value={replace}
              options={[
                { value: "", label: "Keep the strategies as they are" },
                ...selected.map((s) => ({ value: s.id, label: `Supersede ${s.title}` })),
                ...(replace && !selected.some((s) => s.id === replace) ? [{ value: replace, label: "A strategy that is no longer selected" }] : []),
              ]}
              onChange={(v) => {
                setReplace(v);
                edited();
              }}
            />
          ) : null}
          {replace ? (
            <>
              <TextField label="Replacement strategy" required value={title} onChange={(v) => { setTitle(v); edited(); }} />
              <TextArea label="Its approach" required value={approach} onChange={(v) => { setApproach(v); edited(); }} />
              <p className="field-hint">The replacement advances this outcome and supersedes the old strategy, which stays readable.</p>
            </>
          ) : null}
        </fieldset>
        <fieldset className="list-field">
          <legend>Placement (optional)</legend>
          {scopes.map((s) => {
            const e = entryIn(s);
            if (s.roadmap.isError) return <p key={s.key} className="error-text">{`${s.label} could not be read, so its placement is left as it is.`}</p>;
            if (!s.roadmap.data) return <p key={s.key} className="muted">{`Reading ${s.label}…`}</p>;
            if (s.scope.kind === "area" && !e) return <p key={s.key} className="muted">{`It is not in the area in view, so it has no place on ${s.label}.`}</p>;
            return (
              <Select
                key={s.key}
                label={`Its horizon on ${s.label}`}
                value={horizons[s.key] ?? keepHorizon}
                options={[
                  { value: keepHorizon, label: `Keep it where it is (${(e && horizonOf(e)) ?? "Unscheduled"}${e?.source === PlacementSource.GLOBAL_FALLBACK ? ", from the global roadmap" : ""})` },
                  ...labels.map((h) => ({ value: h, label: `Move it to ${h}` })),
                  { value: unscheduled, label: "Move it to Unscheduled" },
                ]}
                onChange={(v) => {
                  setHorizons({ ...horizons, [s.key]: v });
                  edited();
                }}
              />
            );
          })}
        </fieldset>
        <DecisionFields
          note={note}
          onChange={(n) => {
            setNote(n);
            edited();
          }}
          intro="Recording why keeps the reasoning beside the change."
        />
        {failure ? (
          <div className="error-text" role="alert">
            {isStale ? (
              <>
                <p>Something here was changed by someone else since you opened this, so nothing was applied. Everything you chose is kept.</p>
                {overlap.length > 0 ? (
                  <>
                    <p>You both changed these, and applying your changes would replace theirs:</p>
                    <table className="rows compare">
                      <caption className="visually-hidden">Changed by both of you</caption>
                      <thead>
                        <tr>
                          <th scope="col">Field</th>
                          <th scope="col">Theirs now</th>
                          <th scope="col">Yours</th>
                        </tr>
                      </thead>
                      <tbody>
                        {overlap.map((path) => (
                          <tr key={path}>
                            <th scope="row">{path}</th>
                            <td data-label="Theirs now">{readable(fieldValue(draftOf(record), path))}</td>
                            <td data-label="Yours">{readable(fieldValue(draft, path))}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                    <button type="button" className="button" disabled={fetching > 0} onClick={() => { repin(true); }}>
                      Keep mine for these, and theirs elsewhere
                    </button>
                  </>
                ) : (
                  <button type="button" className="button" disabled={fetching > 0} onClick={() => { repin(false); }}>
                    Apply my changes to the current versions
                  </button>
                )}
              </>
            ) : (
              <p>Not done: {failure.message}</p>
            )}
          </div>
        ) : null}
        <div className="dialog-actions">
          <button type="button" className="button" disabled={apply.isPending} onClick={() => dialog.current?.close()}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={apply.isPending || !pinned || isStale}>
            {apply.isPending ? "Working…" : "Apply the change"}
          </button>
        </div>
      </form>
    </dialog>
  );
}
