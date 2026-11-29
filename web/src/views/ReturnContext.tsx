import { create } from "@bufbuild/protobuf";
import { timestampFromDate, TimestampSchema, type Timestamp } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@connectrpc/connect-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";

import { Markdown, UriText } from "../components/Markdown";
import { Loading, Problem } from "../components/RecordTable";
import {
  ActorKind,
  AssessmentJudgment,
  ClientKind,
  type Assessment,
  type ChangeSet,
  type Contribution,
  type Decision,
  type Record as RecordMessage,
  type Reference,
} from "../gen/horizon/v1/resources_pb";
import { ContextSection, HorizonService, type ContextItem, type ContextSectionResult } from "../gen/horizon/v1/service_pb";
import { enumName, isDemo, isoOf, kindOf, stateOf, when } from "../lib/format";
import { scopeOf, scopeParams, toScopeMessage } from "../lib/scope";
import { useAreas } from "../shell/areas";
import { useShellSearch } from "../shell/search";
import { returnLabel } from "./Overview";
import { Archived, day } from "./overview/Rows";
import { SourceLabel } from "./record/Provenance";
import { RecordLink } from "./record/useRecord";
import { ViewFields } from "./record/ViewFields";

export interface ContextViewSearch {
  /** since is a calendar date, YYYY-MM-DD: show what changed from its start. */
  since?: string;
}

/** sinceOf is a valid since date from a URL's search, or nothing. */
export function sinceOf(raw: Record<string, unknown>): string | undefined {
  const s = raw.since;
  if (typeof s !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(s)) return undefined;
  // A date that rolls over, as February 31 does, is not one.
  const d = new Date(`${s}T00:00:00`);
  const back = `${String(d.getFullYear()).padStart(4, "0")}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  return back === s ? s : undefined;
}

/**
 * justBefore is the last instant before a local date begins: the cursor as
 * it stood then excludes a change committed exactly at midnight, which
 * belongs to "since" that date.
 */
function justBefore(date: string): Timestamp {
  const start = timestampFromDate(new Date(`${date}T00:00:00`));
  return create(TimestampSchema, start.nanos > 0 ? { seconds: start.seconds, nanos: start.nanos - 1 } : { seconds: start.seconds - 1n, nanos: 999_999_999 });
}

/** The budget the view asks for, stated beside what it returns. */
const budget = { maxItemsPerSection: 20, maxCharsPerItem: 2000 };

/**
 * contextSections are the sections, in the order docs/ux.md §4 lists them:
 * desired outcomes, selected strategies, actual commitments, unresolved
 * questions, recent decisions, available assessments, and relevant
 * references, with exploration and attributed interpretations beside them.
 */
const contextSections = [
  ContextSection.OUTCOMES,
  ContextSection.STRATEGIES,
  ContextSection.COMMITMENTS,
  ContextSection.INQUIRIES,
  ContextSection.POSSIBILITIES,
  ContextSection.INTERESTS,
  ContextSection.DECISIONS,
  ContextSection.ASSESSMENTS,
  ContextSection.SYNTHESES,
  ContextSection.REFERENCES,
];

const sectionTitles: Record<ContextSection, { title: string; ordered: string }> = {
  [ContextSection.UNSPECIFIED]: { title: "", ordered: "" },
  [ContextSection.OUTCOMES]: { title: "Desired outcomes", ordered: "Proposed, pursuing, and paused; most recently changed first." },
  [ContextSection.STRATEGIES]: { title: "Selected strategies", ordered: "Most recently changed first." },
  [ContextSection.COMMITMENTS]: { title: "Commitments", ordered: "Active and paused; most recently changed first." },
  [ContextSection.INQUIRIES]: { title: "Unresolved questions", ordered: "Open and paused inquiries; most recently changed first." },
  [ContextSection.POSSIBILITIES]: { title: "Possibilities", ordered: "Open and set aside; most recently changed first." },
  [ContextSection.INTERESTS]: { title: "Interests", ordered: "Active and dormant; most recently changed first." },
  [ContextSection.DECISIONS]: { title: "Recent decisions", ordered: "Newest first, by when they were recorded." },
  [ContextSection.ASSESSMENTS]: { title: "Assessments", ordered: "Each outcome's latest, by its as-of date." },
  [ContextSection.SYNTHESES]: { title: "Interpretations", ordered: "Current syntheses, newest first. Each is someone's reading, with its author and sources, not a stored fact." },
  [ContextSection.REFERENCES]: { title: "References", ordered: "The sources cited above, in the order first cited." },
  [ContextSection.CHANGES]: { title: "What changed", ordered: "Oldest first, across every scope." },
};

const limitWords: Record<string, string> = {
  max_items_per_section: "a section held more than its item budget",
  max_total_chars: "the whole read reached its character budget",
};

/**
 * ReturnContext arranges the stored facts and attributed interpretations
 * of a scope from one snapshot, labeled with their dates, with what changed
 * since a chosen date: an arrangement, never a newly written explanation
 * (docs/ux.md §4).
 */
export function ReturnContext() {
  const search = useShellSearch();
  const since = sinceOf(useSearch({ strict: false }));
  const navigate = useNavigate();
  const scope = scopeOf(search);
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  const total = caps.data?.limits?.maxContextChars;
  const head = useQuery(
    HorizonService.method.getChangeHead,
    since ? { asOf: justBefore(since) } : undefined,
    { enabled: since !== undefined },
  );
  const cursor = since ? head.data?.cursor : undefined;
  const ready = total !== undefined && (since === undefined || cursor !== undefined);
  const ctx = useQuery(
    HorizonService.method.getContext,
    ready
      ? {
          scope: toScopeMessage(scope),
          sections: since ? [...contextSections, ContextSection.CHANGES] : contextSections,
          budget: { ...budget, maxTotalChars: total },
          ...(cursor !== undefined ? { sinceCursor: cursor } : {}),
        }
      : undefined,
    { enabled: ready },
  );

  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          {returnLabel(scope)}
        </h1>
        <p>The stored state of this scope, read at one moment and arranged by kind. Nothing here is newly written; interpretations are labeled with who wrote them.</p>
        <p>
          <Link to="/" search={scopeParams(search)}>
            Back to the overview
          </Link>
        </p>
      </div>
      <form
        className="since-form"
        onSubmit={(e) => {
          e.preventDefault();
          const v = new FormData(e.currentTarget).get("since");
          void navigate({ to: ".", search: (prev) => ({ ...prev, since: typeof v === "string" && v ? v : undefined }) });
        }}
      >
        <label htmlFor="since">Show what changed since</label>
        <input key={since ?? ""} id="since" name="since" type="date" className="input" defaultValue={since ?? ""} />
        <button type="submit" className="button">
          Show changes
        </button>
        {since ? (
          <button type="button" className="link-button" onClick={() => void navigate({ to: ".", search: (prev) => ({ ...prev, since: undefined }) })}>
            Stop showing changes
          </button>
        ) : null}
      </form>
      {head.isError ? <Problem operation="Finding the change cursor for that date" error={head.error} /> : null}
      {ctx.isError && !ctx.data ? <Problem operation="Assembling the context" error={ctx.error} /> : null}
      {ctx.isPending && ready ? <Loading /> : null}
      {ctx.data ? (
        <>
          <dl className="context-facts">
            <dt>Scope</dt>
            <dd>
              <ScopeName />
            </dd>
            <dt>Read at</dt>
            <dd>
              change {String(ctx.data.snapshot?.watermark ?? 0n)}, <time dateTime={isoOf(ctx.data.snapshot?.observedAt)}>{when(ctx.data.snapshot?.observedAt)}</time>
            </dd>
            <dt>Budget</dt>
            <dd>
              Up to {budget.maxItemsPerSection} items a section and {budget.maxCharsPerItem.toLocaleString()} characters of text an item. What it leaves out is counted where it was cut.
            </dd>
            {since ? (
              <>
                <dt>Changes since</dt>
                <dd>
                  the start of <time dateTime={since}>{day(timestampFromDate(new Date(`${since}T00:00:00`)))}</time> in this browser's time zone, that is, after change {String(cursor ?? 0n)}
                </dd>
              </>
            ) : null}
          </dl>
          {ctx.data.truncation?.truncated ? (
            <p className="truncated" role="note">
              Not everything fits: {ctx.data.truncation.limitsReached.map((l) => limitWords[l] ?? l).join(", and ")}. Each section below says how many items it left out.
            </p>
          ) : (
            <p className="muted">Everything in the scope fits within the budget; nothing was left out.</p>
          )}
          {ctx.data.sections.map((s) => (
            <ContextSectionView key={s.section} section={s} changes={ctx.data.changes} />
          ))}
        </>
      ) : null}
    </section>
  );
}

/** ScopeName says what the context covers, in words. */
function ScopeName() {
  const search = useShellSearch();
  const scope = scopeOf(search);
  const areas = useAreas();
  if (scope.kind === "global") return <>Every area, and records in none</>;
  if (scope.kind === "unassigned") return <>Records in no area</>;
  const name = areas.entries?.find((e) => e.area?.id === scope.areaId)?.area?.name ?? "the selected area";
  return <>{scope.descendants ? `${name}, with the areas beneath it` : name}</>;
}

function ContextSectionView({ section, changes }: { section: ContextSectionResult; changes: ChangeSet[] }) {
  const meta = sectionTitles[section.section];
  const id = `context-${String(section.section)}`;
  const isChanges = section.section === ContextSection.CHANGES;
  const count = isChanges ? changes.length : section.items.length;
  return (
    <section className="section" aria-labelledby={id}>
      <h2 id={id}>
        {meta.title} <span className="muted count">({count})</span>
      </h2>
      <p className="muted">{meta.ordered}</p>
      {count === 0 ? <p className="muted">None.</p> : null}
      {isChanges ? (
        <ChangeList changes={changes} />
      ) : (
        <ul className="direction">
          {section.items.map((item, i) => (
            <Item key={i} item={item} />
          ))}
        </ul>
      )}
      {section.omitted > 0 ? (
        <p className="truncated">
          {isChanges
            ? `The ${section.omitted === 1 ? "latest change was" : `${String(section.omitted)} latest changes were`} left out by the budget, which keeps the oldest first. Choose a later date to see them, or open History.`
            : `${section.omitted === 1 ? "One more item was" : `${String(section.omitted)} more items were`} left out by the budget.`}
        </p>
      ) : null}
    </section>
  );
}

function Clipped({ fields }: { fields: string[] }) {
  if (fields.length === 0) return null;
  return <p className="truncated">Shortened to fit the budget: {fields.join(", ")}. Open the record for all of it.</p>;
}

function Item({ item }: { item: ContextItem }) {
  const r = item.resource?.resource;
  let body: React.ReactNode;
  switch (r?.case) {
    case "record":
      body = <RecordItem record={r.value} />;
      break;
    case "decision":
      body = <DecisionItem decision={r.value} />;
      break;
    case "assessment":
      body = <AssessmentItem assessment={r.value} />;
      break;
    case "contribution":
      body = <SynthesisItem contribution={r.value} />;
      break;
    case "reference":
      body = <ReferenceItem reference={r.value} />;
      break;
    default:
      return null;
  }
  return (
    <li className="direction-row">
      {body}
      <Clipped fields={item.clipped} />
    </li>
  );
}

function RecordItem({ record }: { record: RecordMessage }) {
  const state = stateOf(record);
  return (
    <>
      <div className="row-head">
        <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: record.id })}>
          {record.title}
        </Link>
        {isDemo(record.externalKeys) ? <span className="demo-tag">demo</span> : null}
        <span className="row-kind">{kindOf(record)}</span>
        <span className={`state ${state.replaceAll(" ", "-")}`}>{state}</span>
        <Archived record={record} />
      </div>
      <p className="row-fact muted">
        Last changed <time dateTime={isoOf(record.meta?.updatedAt)}>{when(record.meta?.updatedAt)}</time>
      </p>
      {record.body ? <Markdown text={record.body} className="row-summary" /> : null}
      <ViewFields record={record} />
    </>
  );
}

function DecisionItem({ decision }: { decision: Decision }) {
  return (
    <>
      <p className="row-head decision-choice">{decision.choice}</p>
      {decision.rationale ? <Markdown text={decision.rationale} className="row-summary" /> : null}
      <p className="row-fact muted">
        {decision.decidedAt ? (
          <>
            Decided <time dateTime={isoOf(decision.decidedAt)}>{day(decision.decidedAt)}</time>,{" "}
          </>
        ) : null}
        recorded <time dateTime={isoOf(decision.meta?.createdAt)}>{when(decision.meta?.createdAt)}</time>
        {decision.decisionMaker?.name ? ` · decided by ${decision.decisionMaker.name}` : ""}
        {decision.supersedesId ? " · replaces an earlier decision" : ""}
      </p>
      {decision.affectedRecordIds.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Concerns:</span>{" "}
          {decision.affectedRecordIds.map((id, i) => (
            <span key={id}>
              {i > 0 ? "; " : ""}
              <RecordLink id={id} />
            </span>
          ))}
        </p>
      ) : null}
    </>
  );
}

function AssessmentItem({ assessment }: { assessment: Assessment }) {
  return (
    <>
      <p className="row-head">
        <RecordLink id={assessment.outcomeId} />{" "}
        <span className={`judgment ${enumName(AssessmentJudgment, assessment.judgment).replaceAll(" ", "-")}`}>{enumName(AssessmentJudgment, assessment.judgment)}</span>
      </p>
      <p className="row-fact muted">
        As of <time dateTime={isoOf(assessment.asOf)}>{day(assessment.asOf)}</time>, against revision {String(assessment.outcomeRevision)} of the outcome
        {assessment.provenance?.attributedTo?.name ? ` · by ${assessment.provenance.attributedTo.name}` : ""}
      </p>
      {assessment.observations.length > 0 ? (
        <ul className="plain-list">
          {assessment.observations.map((o, i) => (
            <li key={i}>
              {o.decimalValue !== undefined ? `${o.decimalValue}${o.unit ? ` ${o.unit}` : ""}: ` : ""}
              {o.text}
            </li>
          ))}
        </ul>
      ) : null}
    </>
  );
}

function SynthesisItem({ contribution }: { contribution: Contribution }) {
  const by = contribution.provenance?.attributedTo;
  const kind = by && by.kind !== ActorKind.UNSPECIFIED ? enumName(ActorKind, by.kind) : "";
  return (
    <>
      <p className="row-head">
        <span className="fact-label">Interpretation of</span> <RecordLink id={contribution.recordId} />
      </p>
      <Markdown text={contribution.body} className="synthesis" />
      <p className="row-fact muted">
        By {by?.name ? `${by.name}${kind ? ` (${kind})` : ""}` : "an author not stated"}, written <time dateTime={isoOf(contribution.meta?.createdAt)}>{when(contribution.meta?.createdAt)}</time>
        {contribution.supersedesId ? " · replaces an earlier synthesis" : ""}
      </p>
      {contribution.provenance && contribution.provenance.sources.length > 0 ? (
        <div className="row-fact">
          <span className="fact-label">Sources:</span>
          <ul className="plain-list">
            {contribution.provenance.sources.map((s) => (
              <li key={`${s.referenceId}:${s.locator}`}>
                <SourceLabel id={s.referenceId} locator={s.locator} />
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <p className="row-fact muted">No source is cited.</p>
      )}
    </>
  );
}

function ReferenceItem({ reference }: { reference: Reference }) {
  return (
    <>
      <p className="row-head">
        <strong>{reference.label || reference.uri}</strong> {reference.typeHint ? <span className="row-kind">{reference.typeHint}</span> : null}
      </p>
      <p className="row-fact muted">
        <UriText uri={reference.uri} />
        {reference.locator ? ` · ${reference.locator}` : ""}
        {reference.sourceTime ? (
          <>
            {" · source dated "}
            <time dateTime={isoOf(reference.sourceTime)}>{day(reference.sourceTime)}</time>
          </>
        ) : (
          " · source date not stated"
        )}
        {reference.pinnedVersion ? ` · pinned at ${reference.pinnedVersion}` : ""}
      </p>
      {reference.excerpt ? <blockquote className="synthesis">{reference.excerpt}</blockquote> : null}
    </>
  );
}

function ChangeList({ changes }: { changes: ChangeSet[] }) {
  if (changes.length === 0) return null;
  return (
    <table className="rows">
      <caption className="visually-hidden">ChangeSets since the chosen date</caption>
      <thead>
        <tr>
          <th scope="col">#</th>
          <th scope="col">What</th>
          <th scope="col">Writer</th>
          <th scope="col">Through</th>
          <th scope="col">Committed</th>
        </tr>
      </thead>
      <tbody>
        {changes.map((c) => (
          <tr key={c.id}>
            <td className="num">{String(c.sequence)}</td>
            <td>
              {c.procedure} <span className="muted">{c.entries.length === 1 ? "1 change" : `${String(c.entries.length)} changes`}</span>
              {c.rationale ? <p className="muted">{c.rationale}</p> : null}
            </td>
            <td data-label="Writer">{c.writer?.displayName || <span className="muted">not recorded</span>}</td>
            <td data-label="Through">
              {c.client ? [enumName(ClientKind, c.client.kind), c.client.label].filter(Boolean).join(" · ") : <span className="muted">not recorded</span>}
            </td>
            <td className="when" data-label="Committed">
              <time dateTime={isoOf(c.committedAt)}>{when(c.committedAt)}</time>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
