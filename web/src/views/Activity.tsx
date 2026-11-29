import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery } from "@connectrpc/connect-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useId, useState } from "react";

import { Markdown } from "../components/Markdown";
import { Loading, Problem } from "../components/RecordTable";
import type { Contribution } from "../gen/horizon/v1/resources_pb";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { isoOf, when } from "../lib/format";
import { scopeOf, toScopeMessage } from "../lib/scope";
import { useShellSearch } from "../shell/search";
import { ExplorationTabs } from "./Exploration";
import { SourceLabel } from "./record/Provenance";
import { Attribution, contributionKindName, RecordPicker, SourceDate } from "./record/support";
import { RecordLink, RecordTitle } from "./record/useRecord";

export interface ActivitySearch {
  /**
   * tag is one or more caller-defined tags; a contribution must carry every
   * one. A list, so a tag may hold a comma; a single string is read as
   * comma-separated, as a person types it.
   */
  tag?: string[];
  /** from and to bound the cited source time, as calendar dates, from the start of from to the end of to. */
  from?: string;
  to?: string;
  /** subject is the record the contributions are about. */
  subject?: string;
}

const date = /^\d{4}-\d{2}-\d{2}$/;
const ulid = /^[0-9A-HJKMNP-TV-Z]{26}$/;

/** activitySearchOf keeps the well-formed Activity filters of a URL's search. */
export function activitySearchOf(raw: Record<string, unknown>): ActivitySearch {
  const out: ActivitySearch = {};
  const tags = Array.isArray(raw.tag) ? raw.tag.filter((t): t is string => typeof t === "string" && t !== "") : tagsOf(typeof raw.tag === "string" ? raw.tag : "");
  if (tags.length > 0) out.tag = tags;
  if (typeof raw.from === "string" && date.test(raw.from)) out.from = raw.from;
  if (typeof raw.to === "string" && date.test(raw.to)) out.to = raw.to;
  if (typeof raw.subject === "string" && ulid.test(raw.subject)) out.subject = raw.subject;
  return out;
}

/** tagsOf splits tags as a person types them, separated by commas. */
export function tagsOf(typed: string): string[] {
  return typed
    .split(",")
    .map((t) => t.trim())
    .filter(Boolean);
}

/** dayAfter is the start of the day after a date, so "to" includes the whole of its day. */
function dayAfter(d: string): Date {
  const next = new Date(`${d}T00:00:00`);
  next.setDate(next.getDate() + 1);
  return next;
}

/**
 * Activity follows attributed contributions across topics and areas,
 * filtered by caller-defined tags, the shell's area, a source period, and a
 * subject. A tag is shown as its author's interpretation, and the time a
 * source was dated is kept apart from when horizon recorded it
 * (docs/ux.md §4). It is a view of contributions; there is no Activity
 * entity and nothing classifies them.
 */
export function Activity() {
  const shell = useShellSearch();
  const filters = activitySearchOf(useSearch({ strict: false }));
  const navigate = useNavigate();
  const id = useId();
  const scope = scopeOf(shell);
  const tags = filters.tag ?? [];
  const [rangeError, setRangeError] = useState("");
  const q = useInfiniteQuery(
    HorizonService.method.listContributions,
    {
      scope: toScopeMessage(scope),
      tags,
      ...(filters.subject ? { recordId: filters.subject } : {}),
      ...(filters.from ? { sourceAfter: timestampFromDate(new Date(`${filters.from}T00:00:00`)) } : {}),
      ...(filters.to ? { sourceBefore: timestampFromDate(dayAfter(filters.to)) } : {}),
      pageSize: 50,
      pageToken: "",
    },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const set = (next: Partial<ActivitySearch>) =>
    void navigate({ to: ".", search: (prev) => ({ ...prev, ...next }) });
  const contributions = q.data?.pages.flatMap((p) => p.contributions) ?? [];
  const filtered = tags.length > 0 || filters.from || filters.to || filters.subject;

  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Activity
        </h1>
        <p>Contributions in this scope, in the order horizon recorded them. Tags are their authors&apos; labels, not a classification.</p>
      </div>
      <ExplorationTabs current="activity" />
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const text = (name: string) => {
            const v = f.get(name);
            return typeof v === "string" && v.trim() ? v.trim() : undefined;
          };
          const from = text("from");
          const to = text("to");
          if (from && to && to < from) {
            setRangeError("The end date is before the start date.");
            return;
          }
          setRangeError("");
          const typed = tagsOf(text("tag") ?? "");
          set({ tag: typed.length > 0 ? typed : undefined, from, to });
        }}
      >
        <div className="field">
          <label htmlFor={`${id}-tag`}>Tags</label>
          <input
            id={`${id}-tag`}
            name="tag"
            className="input"
            key={tags.join("\u0000")}
            defaultValue={tags.join(", ")}
            placeholder="mode:explore"
            aria-describedby={`${id}-tag-hint`}
          />
          <p id={`${id}-tag-hint`} className="field-hint">
            Separate several with commas; each must be present.
          </p>
        </div>
        <div className="field">
          <label htmlFor={`${id}-from`}>Source dated from</label>
          <input id={`${id}-from`} name="from" type="date" className="input" key={filters.from ?? ""} defaultValue={filters.from ?? ""} />
        </div>
        <div className="field">
          <label htmlFor={`${id}-to`}>through</label>
          <input
            id={`${id}-to`}
            name="to"
            type="date"
            className="input"
            key={filters.to ?? ""}
            defaultValue={filters.to ?? ""}
            aria-invalid={rangeError ? true : undefined}
            aria-describedby={rangeError ? `${id}-range-error` : undefined}
          />
        </div>
        <button type="submit" className="button">
          Filter
        </button>
        {rangeError ? (
          <p id={`${id}-range-error`} className="error-text" role="alert">
            {rangeError}
          </p>
        ) : null}
      </form>
      <div className="filters">
        <RecordPicker
          exclude=""
          value={filters.subject ?? ""}
          label="About one subject"
          autoFocus={false}
          onChange={(v) => {
            set({ subject: v || undefined });
          }}
        />
      </div>
      {filtered ? (
        <p className="muted">
          Showing{tags.length > 0 ? ` contributions tagged ${tags.join(" and ")}` : " contributions"}
          {filters.from || filters.to
            ? `, with a source dated ${filters.from ? `from ${filters.from}` : ""}${filters.from && filters.to ? " " : ""}${filters.to ? `through ${filters.to}` : ""} in this browser's time zone`
            : ""}
          {filters.subject ? (
            <>
              , about <RecordTitle id={filters.subject} />
            </>
          ) : null}
          .{" "}
          <button type="button" className="link-button" onClick={() => { set({ tag: undefined, from: undefined, to: undefined, subject: undefined }); }}>
            Clear the filters
          </button>
        </p>
      ) : null}
      {q.isPending ? <Loading /> : null}
      {q.isError && !q.data ? <Problem operation="Listing contributions" error={q.error} /> : null}
      {q.data && contributions.length === 0 ? <p className="muted">No contribution matches.</p> : null}
      <ol className="direction activity">
        {contributions.map((c) => (
          <ActivityItem key={c.id} contribution={c} onTag={(t) => { set({ tag: [t] }); }} onSubject={(s) => { set({ subject: s }); }} />
        ))}
      </ol>
      {q.hasNextPage ? (
        <p className="truncated">
          The first {contributions.length} are shown.{" "}
          <button type="button" className="link-button" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
            {q.isFetchingNextPage ? "Loading…" : "Show more"}
          </button>
        </p>
      ) : null}
    </section>
  );
}

function ActivityItem({ contribution: c, onTag, onSubject }: { contribution: Contribution; onTag: (tag: string) => void; onSubject: (id: string) => void }) {
  return (
    <li className="direction-row">
      <p className="row-head">
        <span className="row-kind">{contributionKindName(c.kind)}</span> on <RecordLink id={c.recordId} />{" "}
        <button type="button" className="link-button" onClick={() => { onSubject(c.recordId); }}>
          Only this subject
          <span className="visually-hidden">
            : <RecordTitle id={c.recordId} />
          </span>
        </button>
      </p>
      <Markdown text={c.body} className="row-summary" />
      {c.tags.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Tagged by its author:</span>{" "}
          {c.tags.map((t) => (
            <button key={t} type="button" className="tag" title="Filter by this tag" onClick={() => { onTag(t); }}>
              {t}
            </button>
          ))}
        </p>
      ) : null}
      <p className="row-fact muted">
        <Attribution provenance={c.provenance} />. Recorded in horizon <time dateTime={isoOf(c.meta?.createdAt)}>{when(c.meta?.createdAt)}</time>
      </p>
      {c.provenance && c.provenance.sources.length > 0 ? (
        <ul className="plain-list sources">
          {c.provenance.sources.map((s, i) => (
            <li key={`${String(i)}:${s.referenceId}`}>
              Source: <SourceLabel id={s.referenceId} locator={s.locator} />
              <SourceDate referenceId={s.referenceId} revision={s.referenceRevision} sourceTime={s.sourceTime} />
            </li>
          ))}
        </ul>
      ) : (
        <p className="row-fact muted">No source is cited.</p>
      )}
    </li>
  );
}
