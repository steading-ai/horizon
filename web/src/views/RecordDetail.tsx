import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { Markdown } from "../components/Markdown";
import { Loading, Problem } from "../components/RecordTable";
import { AllocationIntent, ComparisonOperator, OutcomeMode, OutcomeScale, type Record as RecordMessage } from "../gen/horizon/v1/resources_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../lib/errors";
import { enumName, isDemo, isoOf, kindOf, operatorText, stateOf, when } from "../lib/format";
import { announce } from "../shell/announce";
import { Editor, type Errors } from "./record/Editor";
import { Assessments } from "./record/Assessments";
import { ChangeDirection } from "./record/ChangeDirection";
import { Contributions } from "./record/Contributions";
import { Decisions } from "./record/Decisions";
import { InquiryLead } from "./record/InquiryLead";
import { Memberships } from "./record/Memberships";
import { OutcomeStrategies } from "./record/OutcomeStrategies";
import { conflicts, draftOf, fieldValue, patchOf, paths, rebase, validate, type Draft, type Path } from "./record/model";
import { Provenance } from "./record/Provenance";
import { References } from "./record/References";
import { Relations } from "./record/Relations";
import { StateActions } from "./record/StateActions";
import { RecordTitle, useRecord } from "./record/useRecord";
import { ViewFields } from "./record/ViewFields";


/** Editing is an open draft: what it started from, and what it is now. */
interface Editing {
  base: Draft;
  baseRevision: bigint;
  draft: Draft;
  key: string;
  errors: Errors;
  failure: Failure | null;
  /** theirs is the version saved by someone else while the draft was open. */
  theirs: RecordMessage | null;
}

/**
 * RecordDetail is the one destination for a record from every view
 * (docs/ux.md §2): what it is and where it stands, the moves it can make,
 * its typed fields to read or edit, its areas, and where it came from.
 */
export function RecordDetail({ id, headingLevel }: { id: string; headingLevel: 1 | 2 }) {
  const res = useRecord(id);
  const queryClient = useQueryClient();
  const update = useMutation(HorizonService.method.updateRecord);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [changing, setChanging] = useState(false);
  const editButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef(false);
  useEffect(() => {
    // Closing the form returns the keyboard to the control that opened it.
    if (!editing && returnFocus.current) {
      returnFocus.current = false;
      editButton.current?.focus();
    }
  }, [editing]);

  if (res.isPending) return <Loading />;
  if (res.isError && !res.data) return <Problem operation="Reading the record" error={res.error} />;
  const r = res.data.resource?.resource;
  if (r?.case !== "record") return <p className="muted">Not a record.</p>;
  const rec = r.value;
  const Heading = headingLevel === 1 ? "h1" : "h2";
  const outcome = rec.payload.case === "outcome" ? rec.payload.value : undefined;

  const start = () => {
    const base = draftOf(rec);
    setEditing({ base, baseRevision: rec.meta?.revision ?? 0n, draft: base, key: crypto.randomUUID(), errors: {}, failure: null, theirs: null });
  };
  const close = () => {
    returnFocus.current = true;
    setEditing(null);
  };

  const save = async (e: Editing) => {
    const problems = validate(e.draft);
    if (Object.keys(problems).length > 0) {
      setEditing({ ...e, errors: problems, failure: null });
      focusInvalid();
      return;
    }
    const p = patchOf(rec, e.base, e.draft);
    if (!p) {
      close();
      return;
    }
    setEditing({ ...e, errors: {}, failure: null });
    try {
      await update.mutateAsync({
        idempotencyKey: e.key,
        mutation: {
          recordId: rec.id,
          expectedRevision: e.baseRevision,
          patch: p.patch,
          updateMask: { paths: p.update },
          ...(p.clear.length > 0 ? { clearMask: { paths: p.clear } } : {}),
        },
      });
      announce(`Saved ${e.draft.title}.`);
      await queryClient.invalidateQueries();
      close();
    } catch (err) {
      const f = failureOf(err);
      if (f.conflict) {
        // Someone else saved meanwhile: show what both changed, keep the
        // draft, and let the person decide.
        const fresh = await res.refetch();
        const now = fresh.data?.resource?.resource;
        setEditing((cur) => (cur ? { ...cur, failure: f, theirs: now?.case === "record" ? now.value : null } : cur));
        return;
      }
      setEditing((cur) => (cur ? { ...cur, failure: f, errors: f.field ? { [f.field]: f.message } : {} } : cur));
      if (f.field) focusInvalid();
    }
  };

  return (
    <article aria-labelledby="record-title" className="record-detail">
      <p className="muted record-kicker">
        {kindOf(rec)}
        {outcome ? ` · ${enumName(OutcomeMode, outcome.mode)}` : ""}
        {outcome && outcome.scale !== OutcomeScale.UNSPECIFIED ? ` ${enumName(OutcomeScale, outcome.scale)}` : ""} ·{" "}
        <span className={`state ${stateOf(rec).replaceAll(" ", "-")}`}>{stateOf(rec)}</span>
        {rec.archived ? <span className="state">archived</span> : null}
        {isDemo(rec.externalKeys) ? <span className="demo-tag">demo</span> : null}
      </p>
      <Heading id="record-title" className="detail-title" tabIndex={-1}>
        {rec.title}
      </Heading>
      <p className="muted record-meta">
        Revision <span className="num">{rec.meta?.revision.toString()}</span>, changed <time dateTime={isoOf(rec.meta?.updatedAt)}>{when(rec.meta?.updatedAt)}</time>
      </p>
      {rec.archived ? (
        <div className="notice" role="note">
          This record is archived: kept, linkable, and out of default lists. Restore brings it back.
        </div>
      ) : null}

      {editing ? (
        <EditForm
          editing={editing}
          saving={update.isPending}
          onChange={(draft) => {
            // An edit clears what was said about the last attempt, and after
            // a refusal makes a new attempt under a new key.
            setEditing({
              ...editing,
              draft,
              errors: {},
              key: editing.failure && !editing.theirs ? crypto.randomUUID() : editing.key,
              failure: editing.theirs ? editing.failure : null,
            });
          }}
          onSave={() => void save(editing)}
          onCancel={close}
          onRebase={(theirs) => {
            const saved = draftOf(theirs);
            setEditing({
              ...editing,
              draft: rebase(editing.base, editing.draft, saved),
              base: saved,
              baseRevision: theirs.meta?.revision ?? 0n,
              theirs: null,
              failure: null,
              key: crypto.randomUUID(),
            });
          }}
        />
      ) : (
        <>
          <div className="detail-toolbar">
            <button ref={editButton} type="button" className="button" onClick={start}>
              Edit record
            </button>
            <StateActions record={rec} next={res.data.nextStates} />
            {rec.payload.case === "outcome" && !rec.archived ? (
              <button
                type="button"
                className="button"
                onClick={() => {
                  setChanging(true);
                }}
              >
                Change direction…
              </button>
            ) : null}
          </div>
          {changing ? (
            <ChangeDirection
              record={rec}
              onClose={() => {
                setChanging(false);
              }}
            />
          ) : null}
          <ViewFields record={rec} />
          {rec.body ? <Markdown text={rec.body} className="body" /> : null}
          {rec.tags.length > 0 ? <p className="muted">Tags: {rec.tags.join(", ")}</p> : null}
        </>
      )}
      {rec.payload.case === "outcome" ? (
        <>
          <Assessments record={rec} />
          <OutcomeStrategies record={rec} />
        </>
      ) : null}
      {/* An inquiry leads with its question, then its latest synthesis and what was contributed (docs/ux.md §4). */}
      {rec.payload.case === "inquiry" ? (
        <>
          <InquiryLead record={rec} />
          <Contributions record={rec} />
        </>
      ) : null}
      <Memberships record={rec} />
      <Relations record={rec} />
      <References record={rec} />
      {rec.payload.case !== "inquiry" ? <Contributions record={rec} /> : null}
      <Decisions record={rec} />
      <Provenance record={rec} />
    </article>
  );
}

/** focusInvalid moves the keyboard to the first field marked invalid. */
function focusInvalid() {
  requestAnimationFrame(() => {
    document.querySelector<HTMLElement>('.edit-form [aria-invalid="true"]')?.focus();
  });
}

/** consumed reports whether a control in the form shows an error for key. */
function consumed(key: string): boolean {
  return (paths as readonly string[]).includes(key) || /^[a-z_.]+\[\d+\]$/.test(key);
}

function EditForm({
  editing,
  saving,
  onChange,
  onSave,
  onCancel,
  onRebase,
}: {
  editing: Editing;
  saving: boolean;
  onChange: (d: Draft) => void;
  onSave: () => void;
  onCancel: () => void;
  onRebase: (theirs: RecordMessage) => void;
}) {
  const f = editing.failure;
  const form = useRef<HTMLFormElement>(null);
  // Editing begins at the first field, so the keyboard lands where the
  // work is.
  useEffect(() => {
    form.current?.querySelector<HTMLElement>("input, textarea, select")?.focus();
  }, []);
  const marked = f?.field !== undefined && consumed(f.field);
  const invalid = Object.keys(editing.errors).length > 0 && !f;
  return (
    <form
      ref={form}
      className="edit-form"
      aria-label="Edit the record"
      onSubmit={(e) => {
        e.preventDefault();
        onSave();
      }}
    >
      {editing.theirs ? (
        <Conflict
          base={editing.base}
          draft={editing.draft}
          theirs={editing.theirs}
          onRebase={() => {
            if (editing.theirs) onRebase(editing.theirs);
          }}
          onDiscard={onCancel}
        />
      ) : null}
      <fieldset className="bare" disabled={saving}>
        <legend className="visually-hidden">The record's fields</legend>
        <Editor draft={editing.draft} onChange={onChange} errors={editing.errors} />
      </fieldset>
      {f && !editing.theirs ? (
        <p className="error-text" role="alert">
          {f.unconfirmed
            ? `Could not confirm it was saved: ${f.message}. Saving again sends the same request, which is never applied twice; an edit makes it a new one.`
            : f.conflict
              ? `Not saved: ${f.message} The current version could not be read; close and reopen the record to see it, and your draft stays until you do.`
              : `Not saved: ${f.message}${marked ? " The field concerned is marked above." : ""}`}
        </p>
      ) : null}
      {invalid ? (
        <p className="error-text" role="alert">
          Not saved yet: fix the fields marked above.
        </p>
      ) : null}
      <div className="dialog-actions">
        <button type="button" className="button" onClick={onCancel} disabled={saving}>
          Cancel
        </button>
        <button type="submit" className="button primary" disabled={saving || editing.theirs !== null}>
          {saving ? "Saving…" : "Save"}
        </button>
      </div>
    </form>
  );
}

const labels: Record<Path, string> = {
  title: "Title",
  body: "Body",
  tags: "Tags",
  "interest.focus": "Focus",
  "inquiry.question": "Question",
  "inquiry.open_questions": "Open questions",
  "outcome.desired_condition": "Desired condition",
  "outcome.mode": "Mode",
  "outcome.scale": "Scale",
  "outcome.target_date": "Target date",
  "outcome.review_condition": "Review condition",
  "outcome.criteria": "Criteria",
  "strategy.approach": "Approach",
  "strategy.assumptions": "Assumptions",
  "strategy.review_conditions": "Review conditions",
  "commitment.target_id": "Target",
  "commitment.scope": "Scope",
  "commitment.owner": "Owner",
  "commitment.period": "Period",
  "commitment.review_condition": "Review condition",
  "commitment.allocations": "Allocations",
};


/** Shown is a field's value in a draft, as a person reads it. */
function Shown({ d, path }: { d: Draft; path: Path }) {
  const empty = <span className="muted">empty</span>;
  switch (path) {
    case "outcome.mode":
      return <>{d.outcome ? enumName(OutcomeMode, d.outcome.mode) : empty}</>;
    case "outcome.scale":
      return (
        <>{d.outcome && d.outcome.scale !== OutcomeScale.UNSPECIFIED ? enumName(OutcomeScale, d.outcome.scale) : empty}</>
      );
    case "outcome.criteria":
      return d.outcome?.criteria.length ? (
        <ul className="plain-list">
          {d.outcome.criteria.map((c, i) => (
            <li key={i}>
              {c.description}
              {c.operator !== ComparisonOperator.UNSPECIFIED ? ` (${operatorText(c.operator)} ${c.value}${c.unit ? ` ${c.unit}` : ""})` : ""}
            </li>
          ))}
        </ul>
      ) : (
        empty
      );
    case "inquiry.open_questions":
      return d.inquiry?.openQuestions.length ? <>{d.inquiry.openQuestions.map((q) => q.question + (q.resolved ? " (resolved)" : "")).join("; ")}</> : empty;
    case "strategy.assumptions":
      return d.strategy?.assumptions.length ? <>{d.strategy.assumptions.map((a) => a.statement).join("; ")}</> : empty;
    case "strategy.review_conditions":
      return d.strategy?.reviewConditions.length ? <>{d.strategy.reviewConditions.join("; ")}</> : empty;
    case "commitment.allocations":
      return d.commitment?.allocations.length ? (
        <>
          {d.commitment.allocations
            .map((a) => `${a.resource}: ${a.amount || "amount unspecified"} ${a.unit} (${enumName(AllocationIntent, a.intent)})`)
            .join("; ")}
        </>
      ) : (
        empty
      );
    case "commitment.target_id":
      return d.commitment?.targetId ? <RecordTitle id={d.commitment.targetId} /> : empty;
    case "commitment.owner":
      return d.commitment?.ownerName ? <>{d.commitment.ownerName}</> : empty;
    case "commitment.period":
      return d.commitment && (d.commitment.periodStart || d.commitment.periodEnd) ? (
        <>
          {d.commitment.periodStart || "open"} to {d.commitment.periodEnd || "open"}
        </>
      ) : (
        empty
      );
    default: {
      const v = fieldValue(d, path);
      return typeof v === "string" && v !== "" ? <>{v}</> : empty;
    }
  }
}


/**
 * Conflict says that someone else saved, shows the fields both changed side
 * by side, and offers the deliberate retry: carry the draft onto their
 * revision, keeping what they saved to every field the person left alone,
 * or discard the draft.
 */
function Conflict({
  base,
  draft,
  theirs,
  onRebase,
  onDiscard,
}: {
  base: Draft;
  draft: Draft;
  theirs: RecordMessage;
  onRebase: () => void;
  onDiscard: () => void;
}) {
  const saved = draftOf(theirs);
  const both = conflicts(base, draft, saved);
  const keep = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    keep.current?.focus();
  }, []);
  return (
    <section className="conflict" aria-labelledby="conflict-heading">
      <p id="conflict-heading" role="alert">
        <strong>Someone else saved this record while you were editing</strong> (now revision <span className="num">{theirs.meta?.revision.toString()}</span>
        {theirs.meta?.writer ? `, by ${theirs.meta.writer.displayName}` : ""}). Your draft is kept; nothing of yours was saved.
      </p>
      {both.length > 0 ? (
        <table className="rows compare">
          <caption>Changed by both of you</caption>
          <thead>
            <tr>
              <th scope="col">Field</th>
              <th scope="col">Saved now</th>
              <th scope="col">Your draft</th>
            </tr>
          </thead>
          <tbody>
            {both.map((path) => (
              <tr key={path}>
                <th scope="row">{labels[path]}</th>
                <td>
                  <Shown d={saved} path={path} />
                </td>
                <td>
                  <Shown d={draft} path={path} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <p>They changed none of the fields you changed, so carrying your draft over keeps both.</p>
      )}
      <p className="muted">Carrying your draft over keeps their changes to every field you did not touch.</p>
      <div className="dialog-actions">
        <button type="button" className="button" onClick={onDiscard}>
          Discard my draft
        </button>
        <button ref={keep} type="button" className="button primary" onClick={onRebase}>
          Keep editing my draft against revision {theirs.meta?.revision.toString()}
        </button>
      </div>
    </section>
  );
}
