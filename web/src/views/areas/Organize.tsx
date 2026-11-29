import type { MessageInitShape } from "@bufbuild/protobuf";
import { createClient, type Client } from "@connectrpc/connect";
import { useTransport } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";

import { ErrorReason } from "../../gen/horizon/v1/errors_pb";
import type { MutationSchema } from "../../gen/horizon/v1/mutations_pb";
import { ResourceType, type PlanningPlacement, type Record as RecordMessage, type ResourceRef } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { rehomeTargets, type Parents, type PlacementTarget } from "../../lib/areaTree";
import { failureOf, type Failure } from "../../lib/errors";
import { useAreas } from "../../shell/areas";

type MutationInit = MessageInitShape<typeof MutationSchema>;

/**
 * Proposal is an organizational change, a move or a change of
 * memberships, with what the tree and each subject's areas would be once
 * it applies, so a stranded placement can be offered only roadmaps it
 * would be valid on.
 */
export interface Proposal {
  mutations: MutationInit[];
  rationale: string;
  /** parents is the area tree as the change would leave it. */
  parents: Parents;
  /** order is every area in the tree's order, for listing roadmaps. */
  order: string[];
  /** areasOf is a subject's areas as the change would leave them. */
  areasOf: (subject: RecordMessage) => string[];
}

/** Outcome is how a proposal ended. */
export type Outcome = { kind: "applied" } | { kind: "cancelled" } | { kind: "refused"; failure: Failure };

/** Choice is what the person chose for one stranded placement. */
type Choice = { kind: "remove" } | { kind: "move"; target: PlacementTarget };

/** Stranded is a placement the change would leave invalid, with its subject and where it could go. */
interface Stranded {
  placement: PlanningPlacement;
  subject: RecordMessage;
  targets: PlacementTarget[];
}

const targetKey = (t: PlacementTarget) => (t.kind === "global" ? "global" : t.areaId);
const choiceKey = (c: Choice | undefined) => (c ? (c.kind === "remove" ? "remove" : `move:${targetKey(c.target)}`) : "");

/** resolution is the mutations that carry out one choice. */
function resolution(s: Stranded, c: Choice): MutationInit[] {
  const remove: MutationInit = {
    operation: { case: "removePlanningPlacement", value: { placementId: s.placement.id, expectedRevision: s.placement.meta?.revision ?? 0n } },
  };
  if (c.kind === "remove") return [remove];
  // A placement's scope is part of what it is, so it moves as a removal
  // and a new placement, keeping its horizon and pin.
  return [
    remove,
    {
      operation: {
        case: "setPlanningPlacement",
        value: {
          subjectId: s.subject.id,
          scope: { scope: c.target.kind === "global" ? { case: "global", value: {} } : { case: "areaId", value: c.target.areaId } },
          precondition: { case: "createIfAbsent", value: {} },
          ...(s.placement.horizon !== undefined ? { horizon: s.placement.horizon } : {}),
          pinned: s.placement.pinned,
        },
      },
    },
  ];
}

/** strandedOf reads the placements a refusal named, with their subjects. */
async function strandedOf(client: Client<typeof HorizonService>, affected: ResourceRef[], p: Proposal): Promise<Stranded[]> {
  const out: Stranded[] = [];
  for (const ref of affected.filter((r) => r.type === ResourceType.PLACEMENT)) {
    const got = await client.getResource({ selector: { case: "ref", value: ref } });
    const placement = got.resource?.resource.case === "placement" ? got.resource.resource.value : undefined;
    if (!placement) continue;
    const sub = await client.getResource({ selector: { case: "ref", value: { type: ResourceType.RECORD, id: placement.subjectId } } });
    const subject = sub.resource?.resource.case === "record" ? sub.resource.resource.value : undefined;
    if (!subject) continue;
    const from = placement.scope?.scope.case === "areaId" ? placement.scope.scope.value : undefined;
    out.push({ placement, subject, targets: rehomeTargets(p.areasOf(subject), p.parents, p.order, from) });
  }
  return out;
}

interface Open {
  proposal: Proposal;
  stranded: Stranded[];
  /** invoker had focus when the change was proposed, and gets it back. */
  invoker: Element | null;
  /** note says why the list changed while the dialog was open. */
  note: string;
  resolve: (o: Outcome) => void;
}

/**
 * signature names what a proposal changes, apart from the revisions it
 * read, so choices kept from a refused attempt return only to another
 * attempt at the same change.
 */
function signature(p: Proposal): string {
  return JSON.stringify(p.mutations, (k, v: unknown) => (k === "expectedRevision" ? undefined : typeof v === "bigint" ? String(v) : v));
}

const unreadable = (): Failure => ({
  message: "The change would leave placements invalid, and they could not be read to choose for them.",
  reason: "invalid_placement",
  allowed: [],
  affected: [],
  unconfirmed: false,
  conflict: false,
});

/**
 * useOrganize applies organizational changes. A change that would strand
 * area-scoped placements is not applied: it opens a dialog that shows each
 * one and asks the person to move it to a roadmap where it stays valid, or
 * remove it, and then applies the change and those choices as one
 * ChangeSet. Nothing is discarded or rehomed on the person's behalf. Choices
 * survive a refusal, so trying the same change again starts from them; a
 * cancel forgets them (docs/ux.md §3).
 */
export function useOrganize(): { propose: (p: Proposal) => Promise<Outcome>; dialog: ReactNode; busy: boolean } {
  const transport = useTransport();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState<Open | null>(null);
  const [busy, setBusy] = useState(false);
  const [kept, setKept] = useState<{ signature: string; choices: ReadonlyMap<string, Choice> } | null>(null);
  // A dialog whose owner goes away ends as a cancel, so no caller waits forever.
  const waiting = useRef<((o: Outcome) => void) | null>(null);
  useEffect(
    () => () => {
      waiting.current?.({ kind: "cancelled" });
    },
    [],
  );

  const propose = async (p: Proposal): Promise<Outcome> => {
    const invoker = document.activeElement;
    const client = createClient(HorizonService, transport);
    setBusy(true);
    try {
      const check = await client.validateChangeSet({ mutations: p.mutations, rationale: p.rationale });
      if (!check.valid && check.violation?.reason === ErrorReason.INVALID_PLACEMENT) {
        const stranded = await strandedOf(client, check.violation.affected, p);
        if (stranded.length === 0) return { kind: "refused", failure: unreadable() };
        return await new Promise<Outcome>((resolve) => {
          waiting.current = resolve;
          setOpen({ proposal: p, stranded, invoker, note: "", resolve });
        });
      }
      // Anything else valid or not goes to the service, whose refusal is
      // the one to show.
      await client.applyChangeSet({ idempotencyKey: crypto.randomUUID(), rationale: p.rationale, mutations: p.mutations });
      await queryClient.invalidateQueries();
      return { kind: "applied" };
    } catch (err) {
      await queryClient.invalidateQueries();
      return { kind: "refused", failure: failureOf(err) };
    } finally {
      setBusy(false);
    }
  };

  const dialog = open ? (
    <ResolutionDialog
      open={open}
      initial={kept?.signature === signature(open.proposal) ? kept.choices : new Map()}
      onRestrand={(stranded, note) => {
        setOpen({ ...open, stranded, note });
      }}
      onDone={(o, choices) => {
        setKept(o.kind === "refused" ? { signature: signature(open.proposal), choices } : null);
        setOpen(null);
        waiting.current = null;
        open.resolve(o);
      }}
    />
  ) : null;
  return { propose, dialog, busy };
}

/** Availability is whether a move was found acceptable, or why not. */
type Availability = "checking" | "ok" | { unavailable: string };

function ResolutionDialog({
  open,
  initial,
  onRestrand,
  onDone,
}: {
  open: Open;
  initial: ReadonlyMap<string, Choice>;
  onRestrand: (s: Stranded[], note: string) => void;
  onDone: (o: Outcome, choices: ReadonlyMap<string, Choice>) => void;
}) {
  const { proposal, stranded, note } = open;
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  const transport = useTransport();
  const queryClient = useQueryClient();
  const areas = useAreas({ archived: true });
  const nameOf = (areaId: string) => areas.entries?.find((e) => e.area?.id === areaId)?.area?.name ?? "an area";
  const [chosen, setChosen] = useState<Map<string, Choice>>(() => new Map(initial));
  const [availability, setAvailability] = useState<Map<string, Availability>>(new Map());
  const [pending, setPending] = useState(false);
  const outcome = useRef<Outcome>({ kind: "cancelled" });

  useEffect(() => {
    const d = dialog.current;
    if (d && !d.open) d.showModal();
  }, []);

  // Each move is tried against the service before it is offered: a
  // roadmap that already holds the subject cannot take a second placement
  // of it, and the person learns that here rather than after applying.
  // Every stranded placement leaves its roadmap whatever is chosen for it,
  // so the others are tried as removed; what one choice can do to another
  // is land on the same roadmap, which takenBy below rules out.
  useEffect(() => {
    let live = true;
    const client = createClient(HorizonService, transport);
    for (const s of stranded) {
      const others = stranded.filter((x) => x !== s).flatMap((x) => resolution(x, { kind: "remove" }));
      for (const t of s.targets) {
        const key = `${s.placement.id}:${targetKey(t)}`;
        void client
          .validateChangeSet({ mutations: [...proposal.mutations, ...others, ...resolution(s, { kind: "move", target: t })] })
          .then(
            (v): Availability =>
              v.valid ? "ok" : { unavailable: v.violation?.reason === ErrorReason.DUPLICATE_PLACEMENT ? "it already has a placement there" : "the service would refuse it" },
          )
          .catch((): Availability => ({ unavailable: "it could not be checked" }))
          .then((a) => {
            if (live) setAvailability((prev) => new Map(prev).set(key, a));
          });
      }
    }
    return () => {
      live = false;
    };
  }, [stranded, proposal, transport]);

  /** takenBy is another placement of the same subject already moving to a roadmap. */
  const takenBy = (s: Stranded, t: PlacementTarget) =>
    stranded.find((x) => {
      const c = chosen.get(x.placement.id);
      return x !== s && x.subject.id === s.subject.id && c?.kind === "move" && targetKey(c.target) === targetKey(t);
    });
  const availabilityOf = (s: Stranded, t: PlacementTarget): Availability => {
    if (takenBy(s, t)) return { unavailable: "its other placement is moving there" };
    return availability.get(`${s.placement.id}:${targetKey(t)}`) ?? "checking";
  };
  const choose = (placementId: string, c: Choice) => {
    setChosen((prev) => new Map(prev).set(placementId, c));
  };
  const ready = stranded.every((s) => {
    const c = chosen.get(s.placement.id);
    return c !== undefined && (c.kind === "remove" || availabilityOf(s, c.target) === "ok");
  });

  const close = (o: Outcome) => {
    outcome.current = o;
    dialog.current?.close();
  };
  const apply = async () => {
    setPending(true);
    const client = createClient(HorizonService, transport);
    const mutations = [...proposal.mutations, ...stranded.flatMap((s) => { const c = chosen.get(s.placement.id); return c ? resolution(s, c) : []; })];
    try {
      await client.applyChangeSet({ idempotencyKey: crypto.randomUUID(), rationale: proposal.rationale, mutations });
      await queryClient.invalidateQueries();
      close({ kind: "applied" });
    } catch (err) {
      const f = failureOf(err);
      await queryClient.invalidateQueries();
      if (f.reason === "invalid_placement") {
        // Another placement came to depend on the change meanwhile: it
        // joins the list, and the choices made so far stay.
        const again = await strandedOf(client, f.affected, proposal);
        setPending(false);
        if (again.length === 0) {
          close({ kind: "refused", failure: unreadable() });
          return;
        }
        onRestrand(again, "The list changed: another placement now depends on this change. Your choices so far are kept; choose for the new one too.");
        return;
      }
      setPending(false);
      close({ kind: "refused", failure: f });
    }
  };

  return (
    <dialog
      ref={dialog}
      className="wide"
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-intro`}
      // Keys handled here, Escape above all, stay here: the view the
      // dialog was opened from must not close under it.
      onKeyDown={(e) => {
        e.stopPropagation();
      }}
      onClose={() => {
        onDone(outcome.current, chosen);
        const back = open.invoker;
        requestAnimationFrame(() => {
          if (back instanceof HTMLElement && back.isConnected) back.focus();
          else document.getElementById("view-title")?.focus();
        });
      }}
      onCancel={(e) => {
        if (pending) e.preventDefault();
      }}
    >
      <div className="dialog-form placement-resolution">
        <h2 id={`${id}-title`}>Placements this change would strand</h2>
        <p id={`${id}-intro`}>
          A placement on an area&apos;s roadmap holds only while its subject is in that area or beneath it, and this change would end that for{" "}
          {stranded.length === 1 ? "one placement" : `${String(stranded.length)} placements`}. Choose what happens to each. Nothing has changed yet: the change and
          your choices apply together, or not at all.
        </p>
        <p role="status">{note}</p>
        {stranded.map((s) => {
          const from = s.placement.scope?.scope.case === "areaId" ? nameOf(s.placement.scope.scope.value) : "the global roadmap";
          const label = `${s.subject.title}: ${s.placement.horizon ?? "unscheduled"}${s.placement.pinned ? ", pinned" : ""}, on ${from}'s roadmap`;
          const current = chosen.get(s.placement.id);
          return (
            <fieldset key={s.placement.id} className="choice stranded">
              <legend>{label}</legend>
              <label className="toggle">
                <input type="radio" name={`${id}-${s.placement.id}`} checked={current?.kind === "remove"} onChange={() => { choose(s.placement.id, { kind: "remove" }); }} />
                Remove this placement
              </label>
              {s.targets.map((t) => {
                const a = availabilityOf(s, t);
                const where = t.kind === "global" ? "the global roadmap" : `${nameOf(t.areaId)}'s roadmap`;
                return (
                  <label key={targetKey(t)} className="toggle">
                    <input
                      type="radio"
                      name={`${id}-${s.placement.id}`}
                      disabled={a !== "ok"}
                      checked={choiceKey(current) === `move:${targetKey(t)}`}
                      onChange={() => { choose(s.placement.id, { kind: "move", target: t }); }}
                    />
                    Move it to {where}
                    {a === "ok" ? null : <span className="muted">{a === "checking" ? " (checking…)" : ` (not available: ${a.unavailable})`}</span>}
                  </label>
                );
              })}
            </fieldset>
          );
        })}
        <div className="dialog-actions">
          <button type="button" className="button" disabled={pending} onClick={() => { close({ kind: "cancelled" }); }}>
            Cancel, change nothing
          </button>
          <button type="button" className="button primary" disabled={!ready || pending} onClick={() => void apply()}>
            {pending ? "Applying…" : "Apply the change and these choices"}
          </button>
        </div>
      </div>
    </dialog>
  );
}
