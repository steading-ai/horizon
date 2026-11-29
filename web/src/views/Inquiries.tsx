import { Link } from "@tanstack/react-router";

import { Loading } from "../components/RecordTable";
import { InquiryState, type Record as RecordMessage } from "../gen/horizon/v1/resources_pb";
import { isDemo, stateOf } from "../lib/format";
import { useAreas } from "../shell/areas";
import { useShellSearch } from "../shell/search";
import { RecentText, useRecentContributions, type Recents } from "./Exploration";
import { RecordList } from "./RecordList";
import { useScopedRecords } from "./scoped";

/**
 * Inquiries lists the questions being developed in the scope, each led by
 * its question, with how many questions stay open and what has been
 * contributed. Open and paused ones come first; answered and closed ones
 * stay one step away.
 */
export function Inquiries() {
  const list = useScopedRecords(["inquiry"]);
  const recent = useRecentContributions();
  const all = list.records ?? [];
  const live = all.filter((r) => r.payload.case === "inquiry" && (r.payload.value.state === InquiryState.OPEN || r.payload.value.state === InquiryState.PAUSED));
  const done = all.filter((r) => !live.includes(r));
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Inquiries
        </h1>
        <p>Questions being developed, with their findings. Answering or closing one changes nothing else.</p>
      </div>
      {list.isPending ? <Loading /> : null}
      {list.scopeGone ? <RecordList list={list} caption="Inquiries" empty="" /> : null}
      {list.records && all.length === 0 ? <p className="muted">No inquiry in this scope. Start one with New inquiry.</p> : null}
      <ul className="direction">
        {live.map((r) => (
          <InquiryRow key={r.id} record={r} recent={recent} />
        ))}
      </ul>
      {done.length > 0 ? (
        <details className="retracted">
          <summary>Answered or closed ({done.length})</summary>
          <ul className="direction">
            {done.map((r) => (
              <InquiryRow key={r.id} record={r} recent={recent} />
            ))}
          </ul>
        </details>
      ) : null}
      {list.hasMore ? (
        <p className="truncated">
          The first {all.length} are shown.{" "}
          <button type="button" className="link-button" onClick={list.more}>
            Show more
          </button>
        </p>
      ) : null}
    </section>
  );
}

function InquiryRow({ record: r, recent }: { record: RecordMessage; recent: Recents }) {
  const search = useShellSearch();
  const areas = useAreas();
  if (r.payload.case !== "inquiry") return null;
  const q = r.payload.value;
  const state = stateOf(r);
  const names = r.areaIds.map((id) => areas.entries?.find((e) => e.area?.id === id)?.area?.name ?? "an archived area");
  return (
    <li className={search.record === r.id ? "direction-row selected" : "direction-row"} aria-current={search.record === r.id ? "true" : undefined}>
      <div className="row-head">
        <Link className="row-title" to="." resetScroll={false} search={(prev) => ({ ...prev, record: r.id })}>
          {r.title}
        </Link>
        {isDemo(r.externalKeys) ? <span className="demo-tag">demo</span> : null}
        <span className={`state ${state.replaceAll(" ", "-")}`}>{state}</span>
        <span className="row-areas">{names.length > 0 ? names.join(" · ") : "No area"}</span>
      </div>
      <p className="row-summary">{q.question}</p>
      <p className="row-fact muted">
        <RecentText recents={recent} id={r.id} />
        {" · "}
        {q.openQuestions.length === 1 ? "1 open question" : `${String(q.openQuestions.length)} open questions`}
      </p>
    </li>
  );
}
