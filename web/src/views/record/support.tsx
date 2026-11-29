import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import { useEffect, useId, useRef, useState } from "react";

import { ActorKind, ContributionKind, ProvenanceOrigin, ResourceType, type Actor, type Provenance } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { enumName, kindOf } from "../../lib/format";
import { RecordLink, RecordTitle } from "./useRecord";

// Pieces the supporting sections of a record's detail share: names for
// the other end of a relation, a record picker, attribution, and dates.

const dayFormat = new Intl.DateTimeFormat(undefined, { year: "numeric", month: "short", day: "numeric" });

/** dayOf is a timestamp as a calendar date. */
export function dayOf(ts: Timestamp | undefined): string {
  return ts ? dayFormat.format(timestampDate(ts)) : "";
}

/** ageOf says how long ago a time was, in whole days, from now. */
export function ageOf(ts: Timestamp | undefined, now: Date = new Date()): string {
  if (!ts) return "";
  const days = Math.floor((now.getTime() - timestampDate(ts).getTime()) / 86_400_000);
  if (days < 0) return "in the future";
  if (days === 0) return "today";
  if (days === 1) return "1 day ago";
  if (days < 60) return `${String(days)} days ago`;
  const months = Math.floor(days / 30.44);
  if (months < 24) return `${String(months)} months ago`;
  return `${String(Math.floor(days / 365.25))} years ago`;
}

/** actorText names an actor and says whether a person or an agent, or that no one was stated. */
export function actorText(a: Actor | undefined): string {
  if (!a?.name) return "not stated";
  return a.kind === ActorKind.UNSPECIFIED ? a.name : `${a.name} (${enumName(ActorKind, a.kind)})`;
}

/** Attribution says who a resource is attributed to and how it came to be written. */
export function Attribution({ provenance }: { provenance: Provenance | undefined }) {
  const origin = provenance?.origin ? enumName(ProvenanceOrigin, provenance.origin) : "";
  return (
    <>
      {provenance?.attributedTo?.name ? `by ${actorText(provenance.attributedTo)}` : "attribution not stated"}
      {origin ? `, ${origin}` : ""}
    </>
  );
}

/** contributionKindName is a contribution kind by its short name. */
export function contributionKindName(k: ContributionKind): string {
  return enumName(ContributionKind, k);
}

/** EndpointName names the other end of a relation, whatever its type. */
export function EndpointName({ type, id }: { type: ResourceType; id: string }) {
  if (type === ResourceType.RECORD) return <RecordLink id={id} />;
  return <SupportingName type={type} id={id} />;
}

function SupportingName({ type, id }: { type: ResourceType; id: string }) {
  const res = useQuery(HorizonService.method.getResource, { selector: { case: "ref", value: { type, id } } });
  const r = res.data?.resource?.resource;
  if (!r) return <span className="muted">{res.isError ? `a ${enumName(ResourceType, type)} that is not available` : "…"}</span>;
  switch (r.case) {
    case "reference":
      return <strong>{r.value.label || r.value.uri}</strong>;
    case "contribution":
      return (
        <>
          a {contributionKindName(r.value.kind)} on <RecordLink id={r.value.recordId} />
        </>
      );
    case "assessment":
      return (
        <>
          an assessment of <RecordLink id={r.value.outcomeId} />
        </>
      );
    default:
      return <span className="muted">a {enumName(ResourceType, type)}</span>;
  }
}

/**
 * useFormToggle opens and closes an inline form and keeps the keyboard
 * with it: the form's first field takes focus as it opens (autoFocus), and
 * closing returns focus to the control that opened it, as the record's own
 * editor does.
 */
export function useFormToggle() {
  const [open, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const back = useRef(false);
  useEffect(() => {
    if (!open && back.current) {
      back.current = false;
      opener.current?.focus();
    }
  }, [open]);
  return {
    open,
    opener,
    show: () => {
      setOpen(true);
    },
    hide: () => {
      back.current = true;
      setOpen(false);
    },
  };
}

/** focusById moves focus to an element once the next frame has drawn it, such as a section's heading after its item left. */
export function focusById(id: string) {
  requestAnimationFrame(() => {
    document.getElementById(id)?.focus();
  });
}

/**
 * RecordPicker chooses another record by title, narrowed as a person
 * types; the record shown is never offered, since nothing relates to
 * itself. Records arrive a page at a time, with the route to the next.
 */
export function RecordPicker({
  exclude,
  value,
  onChange,
  label,
  autoFocus = true,
}: {
  exclude: string;
  value: string;
  onChange: (id: string) => void;
  label: string;
  /** autoFocus takes focus as a form leading with the picker opens; a picker among filters does not. */
  autoFocus?: boolean;
}) {
  const id = useId();
  const [filter, setFilter] = useState("");
  const records = useInfiniteQuery(
    HorizonService.method.listRecords,
    { pageSize: 200, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const loaded = records.data?.pages.flatMap((p) => p.records) ?? [];
  // The chosen record stays offered while the filter hides others, so the
  // select never seems to have lost it.
  const shown = loaded.filter(
    (r) => r.id !== exclude && (r.id === value || r.title.toLowerCase().includes(filter.trim().toLowerCase())),
  );
  return (
    <div className="field">
      <label htmlFor={`${id}-filter`}>{label}</label>
      <input
        id={`${id}-filter`}
        className="input"
        type="search"
        placeholder="Type to narrow by title"
        // The picker leads its form, which opened to be filled in.
        autoFocus={autoFocus}
        value={filter}
        onChange={(e) => {
          setFilter(e.target.value);
        }}
      />
      <select
        aria-label={`${label}: choose one`}
        className="input"
        value={value}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      >
        <option value="">{records.isPending ? "Loading…" : `Choose from ${String(shown.length)}`}</option>
        {shown.map((r) => (
          <option key={r.id} value={r.id}>
            {r.title} ({kindOf(r)})
          </option>
        ))}
      </select>
      {records.hasNextPage ? (
        <p className="field-hint">
          The first {loaded.length} records are listed.{" "}
          <button type="button" className="link-button" disabled={records.isFetchingNextPage} onClick={() => void records.fetchNextPage()}>
            {records.isFetchingNextPage ? "Loading…" : "Load more records"}
          </button>
        </p>
      ) : null}
      {value ? (
        <p className="field-hint">
          Chosen: <RecordTitle id={value} />
        </p>
      ) : null}
    </div>
  );
}

/**
 * SourceDate says when a cited source is dated: the time the citation
 * gives, or else the cited reference's own as of the revision cited,
 * saying which; never the time horizon recorded anything.
 */
export function SourceDate({ referenceId, revision, sourceTime }: { referenceId: string; revision: bigint; sourceTime: Timestamp | undefined }) {
  // The revision cited, which is the one the service dates a citation by.
  const ref = useQuery(
    HorizonService.method.getResource,
    { selector: { case: "ref", value: { type: ResourceType.REFERENCE, id: referenceId } }, ...(revision > 0n ? { revision } : {}) },
    { enabled: sourceTime === undefined },
  );
  if (sourceTime) {
    return (
      <span className="muted">
        {" "}
        · the cited passage is dated <time dateTime={timestampDate(sourceTime).toISOString()}>{dayOf(sourceTime)}</time>
      </span>
    );
  }
  const r = ref.data?.resource?.resource;
  const own = r?.case === "reference" ? r.value.sourceTime : undefined;
  if (!r) return null;
  return own ? (
    <span className="muted">
      {" "}
      · the source is dated <time dateTime={timestampDate(own).toISOString()}>{dayOf(own)}</time>
    </span>
  ) : (
    <span className="muted"> · the source states no date</span>
  );
}
