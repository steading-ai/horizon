import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { createClient } from "@connectrpc/connect";
import { useMutation, useQuery, useTransport } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";

import { UriText } from "../../components/Markdown";
import { RelationKind, ResourceType, type Record as RecordMessage, type Reference, type Relation } from "../../gen/horizon/v1/resources_pb";
import { ArchiveFilter, HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { isoOf, kindOf } from "../../lib/format";
import { allowedKinds, phrases } from "../../lib/relations";
import { announce } from "../../shell/announce";
import { useRelations } from "./Relations";
import { ageOf, dayOf, useFormToggle } from "./support";

/**
 * References lists the sources attached to a record, through the
 * relations that run from them to it: each with its label, type hint,
 * locator, excerpt, and when its source is dated and how long ago. A URI
 * is shown and copyable, and only an http, https, or mailto one is a link;
 * nothing is fetched (docs/ux.md §6, docs/domain-model.md §7).
 */
export function References({ record }: { record: RecordMessage }) {
  const list = useRelations(record.id);
  const { open: addOpen, opener: addOpener, show: showAdd, hide: hideAdd } = useFormToggle();
  const attached = (list.data?.relations ?? []).filter((r) => r.source?.type === ResourceType.REFERENCE && r.target?.id === record.id);
  const active = attached.filter((r) => !r.removed);
  const retracted = attached.filter((r) => r.removed);
  return (
    <section className="detail-section" aria-labelledby="references-heading">
      <div className="section-head">
        <h3 id="references-heading">References</h3>
        {!addOpen ? (
          <button ref={addOpener} type="button" className="link-button" onClick={showAdd}>
            Add a reference
          </button>
        ) : null}
      </div>
      {addOpen ? <AddReference record={record} onDone={hideAdd} /> : null}
      {list.data && active.length === 0 ? <p className="muted">No reference is attached.</p> : null}
      <ul className="plain-list">
        {active.map((r) => (
          <ReferenceItem key={r.id} relation={r} />
        ))}
      </ul>
      {list.data?.nextPageToken ? (
        <p className="truncated">
          This record has more relations than one read lists, so references attached later may not be shown. The CLI&apos;s <code>horizon relation list</code> pages
          through them all.
        </p>
      ) : null}
      {retracted.length > 0 ? (
        <details className="retracted">
          <summary>No longer attached ({retracted.length})</summary>
          <ul className="plain-list">
            {retracted.map((r) => (
              <ReferenceItem key={r.id} relation={r} />
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  );
}

function ReferenceItem({ relation }: { relation: Relation }) {
  const id = relation.source?.id ?? "";
  const res = useQuery(HorizonService.method.getResource, { selector: { case: "ref", value: { type: ResourceType.REFERENCE, id } } });
  const r = res.data?.resource?.resource;
  const how = `${phrases[relation.kind].out} this record`;
  if (r?.case !== "reference") {
    return (
      <li className="reference">
        {res.isError ? (
          <span className="muted">
            A reference that is not available ({id}). It {how.toLowerCase()}; the link failed, not the knowledge that it was cited.
          </span>
        ) : (
          <span className="muted">…</span>
        )}
      </li>
    );
  }
  const ref = r.value;
  return (
    <li className={relation.removed ? "reference removed" : "reference"}>
      <p className="row-head">
        <strong>{ref.label || ref.uri}</strong>
        {ref.typeHint ? <span className="row-kind">{ref.typeHint}</span> : null}
        <span className="muted">{how}</span>
        {ref.archived ? <span className="state">archived</span> : null}
      </p>
      <p className="row-fact">
        <UriText uri={ref.uri} />
        {ref.locator ? <span className="muted"> · at {ref.locator}</span> : null}
      </p>
      <p className="row-fact muted">
        {ref.sourceTime ? (
          <>
            Source dated <time dateTime={isoOf(ref.sourceTime)}>{dayOf(ref.sourceTime)}</time>, {ageOf(ref.sourceTime)}
          </>
        ) : (
          "Source date not stated"
        )}
        {ref.pinnedVersion ? ` · pinned at ${ref.pinnedVersion}` : ""}
      </p>
      {ref.excerpt ? <blockquote className="synthesis">{ref.excerpt}</blockquote> : null}
      {relation.rationale ? <p className="row-fact">{relation.rationale}</p> : null}
    </li>
  );
}

function AddReference({ record, onDone }: { record: RecordMessage; onDone: () => void }) {
  const id = useId();
  const queryClient = useQueryClient();
  const transport = useTransport();
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  const apply = useMutation(HorizonService.method.applyChangeSet);
  const kinds = allowedKinds(caps.data?.relationRules ?? [], { type: "reference" }, { type: "record", kind: kindOf(record) });
  const [f, setF] = useState({ uri: "", label: "", typeHint: "", locator: "", excerpt: "", sourceDate: "", rationale: "" });
  const [kind, setKind] = useState<RelationKind>(RelationKind.INFORMS);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [saving, setSaving] = useState(false);
  const field = (name: keyof typeof f) => ({
    id: `${id}-${name}`,
    className: "input",
    value: f[name],
    onChange: (e: { target: { value: string } }) => {
      setF({ ...f, [name]: e.target.value });
    },
  });

  const save = async () => {
    const uri = f.uri.trim();
    if (!uri || !kinds.includes(kind)) return;
    setFailure(null);
    setSaving(true);
    try {
      // The same source at the same place is one reference, reused rather
      // than stored twice.
      const client = createClient(HorizonService, transport);
      const locator = f.locator.trim();
      // An empty locator filters nothing, so every page of the URI's
      // references is read for the exact pair.
      let existing: Reference | undefined;
      let pageToken = "";
      do {
        const page = await client.listReferences({ uri, locator, archive: ArchiveFilter.EXCLUDE, pageSize: 200, pageToken });
        existing = page.references.find((r) => r.uri === uri && r.locator === locator);
        pageToken = page.nextPageToken;
      } while (!existing && pageToken);
      const relation = {
        kind,
        source: { type: ResourceType.REFERENCE, id: existing ? existing.id : "ref" },
        target: { type: ResourceType.RECORD, id: record.id },
        rationale: f.rationale,
      };
      await apply.mutateAsync({
        idempotencyKey: crypto.randomUUID(),
        mutations: [
          ...(existing
            ? []
            : [
                {
                  operation: {
                    case: "createReference" as const,
                    value: {
                      alias: "ref",
                      reference: {
                        uri,
                        label: f.label.trim(),
                        typeHint: f.typeHint.trim(),
                        locator,
                        excerpt: f.excerpt,
                        ...(f.sourceDate ? { sourceTime: timestampFromDate(new Date(`${f.sourceDate}T00:00:00`)) } : {}),
                      },
                    },
                  },
                },
              ]),
          { operation: { case: "createRelation" as const, value: { relation } } },
        ],
      });
      announce(existing ? "Attached the existing reference." : "Reference added and attached.");
      await queryClient.invalidateQueries();
      onDone();
    } catch (err) {
      setFailure(failureOf(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      className="support-form"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <p className="field-hint">The URI is stored as given and never opened. Any scheme is accepted; only http, https, and mailto become links.</p>
      <div className="field">
        <label htmlFor={`${id}-uri`}>URI (required)</label>
        {/* The form opened to be filled in, URI first. */}
        <input {...field("uri")} required autoFocus />
      </div>
      <div className="field">
        <label htmlFor={`${id}-label`}>Label</label>
        <input {...field("label")} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-typeHint`}>Type hint</label>
        <input {...field("typeHint")} placeholder="conversation, document, repository…" />
      </div>
      <div className="field">
        <label htmlFor={`${id}-locator`}>Locator</label>
        <input {...field("locator")} placeholder="A section, line, or timestamp within it" />
      </div>
      <div className="field">
        <label htmlFor={`${id}-excerpt`}>Excerpt</label>
        <textarea {...field("excerpt")} rows={3} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-sourceDate`}>Source date</label>
        <input {...field("sourceDate")} type="date" />
      </div>
      <div className="field">
        <label htmlFor={`${id}-kind`}>How it bears on this record</label>
        <select
          id={`${id}-kind`}
          className="input"
          value={String(kind)}
          onChange={(e) => {
            const k = kinds.find((x) => String(x) === e.target.value);
            if (k !== undefined) setKind(k);
          }}
        >
          {kinds.map((k) => (
            <option key={k} value={String(k)}>
              {phrases[k].out} this record
            </option>
          ))}
        </select>
      </div>
      <div className="field">
        <label htmlFor={`${id}-rationale`}>Rationale (optional)</label>
        <input {...field("rationale")} />
      </div>
      {failure ? (
        <p className="error-text" role="alert">
          Not added: {failure.message}
        </p>
      ) : null}
      <div className="actions">
        <button type="submit" className="button primary" disabled={saving || !f.uri.trim()}>
          Add reference
        </button>
        <button type="button" className="link-button" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}
