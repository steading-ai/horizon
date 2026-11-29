import { useQuery } from "@connectrpc/connect-query";

import { Markdown } from "../../components/Markdown";
import { ContributionKind, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { isoOf, when } from "../../lib/format";
import { SourceLabel } from "./Provenance";
import { Attribution, focusById, SourceDate } from "./support";

/**
 * InquiryLead offers an inquiry's latest current synthesis as a way in:
 * the last one in the service's recorded order that nothing has replaced,
 * labeled as its author's interpretation, with its date and sources. It is
 * never promoted to the inquiry's account, and every contribution stays one
 * step away (docs/ux.md §4).
 */
export function InquiryLead({ record }: { record: RecordMessage }) {
  const syntheses = useQuery(HorizonService.method.listContributions, { recordId: record.id, kinds: [ContributionKind.SYNTHESIS], pageSize: 200 });
  const all = useQuery(HorizonService.method.listContributions, { recordId: record.id, includeSuperseded: true, pageSize: 200 });
  const current = syntheses.data?.contributions ?? [];
  // The service lists oldest first, so the latest is the last on the last
  // page; past one page, this says so rather than pick the wrong one.
  const latest = syntheses.data?.nextPageToken ? undefined : current.at(-1);
  const listed = all.data?.contributions ?? [];
  const now = listed.filter((c) => c.supersededById === "").length;
  const replaced = listed.length - now;
  if (syntheses.isError || all.isError) {
    return (
      <section className="detail-section inquiry-lead" aria-labelledby="lead-heading">
        <h3 id="lead-heading">Latest synthesis</h3>
        <p className="error-text">The contributions could not be read: {(syntheses.error ?? all.error)?.message}</p>
      </section>
    );
  }
  if (!syntheses.data || !all.data) return null;
  return (
    <section className="detail-section inquiry-lead" aria-labelledby="lead-heading">
      <h3 id="lead-heading">Latest synthesis</h3>
      {latest ? (
        <>
          <p className="row-fact muted">
            An interpretation <Attribution provenance={latest.provenance} />, written <time dateTime={isoOf(latest.meta?.createdAt)}>{when(latest.meta?.createdAt)}</time>
            {latest.supersedesId ? "; it replaces an earlier synthesis" : ""}
            {current.length === 2 ? "; one other current synthesis stands beside it" : current.length > 2 ? `; ${String(current.length - 1)} other current syntheses stand beside it` : ""}.
          </p>
          <Markdown text={latest.body} className="synthesis" />
          {latest.provenance && latest.provenance.sources.length > 0 ? (
            <ul className="plain-list sources">
              {latest.provenance.sources.map((s, i) => (
                <li key={`${String(i)}:${s.referenceId}`}>
                  Source: <SourceLabel id={s.referenceId} locator={s.locator} />
                  <SourceDate referenceId={s.referenceId} revision={s.referenceRevision} sourceTime={s.sourceTime} />
                </li>
              ))}
            </ul>
          ) : (
            <p className="row-fact muted">It cites no source.</p>
          )}
        </>
      ) : (
        <p className="muted">
          {syntheses.data.nextPageToken
            ? "This inquiry has more syntheses than one read lists; they are all below."
            : "No synthesis yet. The contributions below are the record so far."}
        </p>
      )}
      {latest?.tags.length ? <p className="row-fact muted">Tagged by its author: {latest.tags.join(", ")}</p> : null}
      <p className="row-fact">
        <button
          type="button"
          className="link-button"
          onClick={() => {
            focusById("contributions-heading");
          }}
        >
          {now === 1 ? "See the one current contribution" : `See all ${String(now)} current contributions`}
          {replaced > 0 ? ` and ${String(replaced)} replaced` : ""}
          {all.data.nextPageToken ? " listed so far" : ""}, by kind
        </button>
      </p>
    </section>
  );
}
