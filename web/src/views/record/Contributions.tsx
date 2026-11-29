import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";

import { Markdown } from "../../components/Markdown";
import { ActorKind, ContributionKind, type Contribution, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { isoOf, when } from "../../lib/format";
import { announce } from "../../shell/announce";
import { SourceLabel } from "./Provenance";
import { Attribution, contributionKindName, dayOf, focusById, useFormToggle } from "./support";

const kinds = [ContributionKind.FINDING, ContributionKind.OBSERVATION, ContributionKind.QUESTION, ContributionKind.REFLECTION, ContributionKind.SYNTHESIS];
const plural: Record<ContributionKind, string> = {
  [ContributionKind.UNSPECIFIED]: "",
  [ContributionKind.FINDING]: "Findings",
  [ContributionKind.OBSERVATION]: "Observations",
  [ContributionKind.QUESTION]: "Questions",
  [ContributionKind.REFLECTION]: "Reflections",
  [ContributionKind.SYNTHESIS]: "Syntheses",
};

const anchor = (id: string) => `contribution-${id}`;

/** goTo moves the reader to a contribution in the list, as a link within the page would. */
function goTo(id: string) {
  const el = document.getElementById(anchor(id));
  el?.scrollIntoView({ block: "nearest" });
  el?.focus();
}

/**
 * Contributions lists what has been contributed to a record, by kind,
 * with author, sources and their dates, recorded time, and tags. A
 * superseded one stays visible as superseded, linked to its replacement,
 * since a correction appends and never rewrites (docs/domain-model.md §7).
 */
export function Contributions({ record }: { record: RecordMessage }) {
  const list = useQuery(HorizonService.method.listContributions, { recordId: record.id, includeSuperseded: true, pageSize: 200 });
  const { open: addOpen, opener: addOpener, show: showAdd, hide: hideAdd } = useFormToggle();
  const all = list.data?.contributions ?? [];
  return (
    <section className="detail-section" aria-labelledby="contributions-heading">
      <div className="section-head">
        <h3 id="contributions-heading" tabIndex={-1}>
          Contributions
        </h3>
        {!addOpen ? (
          <button ref={addOpener} type="button" className="link-button" onClick={showAdd}>
            Add a contribution
          </button>
        ) : null}
      </div>
      {addOpen ? <ContributionForm recordId={record.id} onDone={hideAdd} /> : null}
      {list.data && all.length === 0 ? <p className="muted">Nothing contributed yet.</p> : null}
      {kinds.map((k) => {
        const of = all.filter((c) => c.kind === k);
        if (of.length === 0) return null;
        return (
          <div key={k} className="relation-group">
            <h4>
              {plural[k]} <span className="muted count">({of.length})</span>
            </h4>
            <ul className="plain-list">
              {of.map((c) => (
                <ContributionItem key={c.id} contribution={c} recordId={record.id} />
              ))}
            </ul>
          </div>
        );
      })}
      {list.data?.nextPageToken ? (
        <p className="truncated">
          The first 200 contributions are shown. The CLI&apos;s <code>horizon contribution list</code> pages through them all.
        </p>
      ) : null}
    </section>
  );
}

function ContributionItem({ contribution: c, recordId }: { contribution: Contribution; recordId: string }) {
  const { open: supersedeOpen, opener: supersedeOpener, show: showSupersede, hide: hideSupersede } = useFormToggle();
  const superseded = c.supersededById !== "";
  const what = `this ${contributionKindName(c.kind)}`;
  return (
    <li id={anchor(c.id)} tabIndex={-1} className={superseded ? "contribution superseded" : "contribution"}>
      {superseded ? (
        <p className="row-fact">
          <span className="state">superseded</span>{" "}
          <button type="button" className="link-button" onClick={() => { goTo(c.supersededById); }}>
            See its replacement<span className="visually-hidden"> of {what}</span>
          </button>
        </p>
      ) : null}
      <Markdown text={c.body} />
      <p className="row-fact muted">
        {contributionKindName(c.kind)} <Attribution provenance={c.provenance} />, recorded <time dateTime={isoOf(c.meta?.createdAt)}>{when(c.meta?.createdAt)}</time>
        {c.tags.length > 0 ? ` · tags: ${c.tags.join(", ")}` : ""}
      </p>
      {c.provenance && c.provenance.sources.length > 0 ? (
        <ul className="plain-list sources">
          {c.provenance.sources.map((s, i) => (
            <li key={`${String(i)}:${s.referenceId}:${s.locator}`}>
              Source: <SourceLabel id={s.referenceId} locator={s.locator} />
              {s.sourceTime ? (
                <span className="muted">
                  {" "}
                  · dated <time dateTime={isoOf(s.sourceTime)}>{dayOf(s.sourceTime)}</time>
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {c.supersedesId ? (
        <p className="row-fact">
          <button type="button" className="link-button" onClick={() => { goTo(c.supersedesId); }}>
            Replaces an earlier contribution<span className="visually-hidden">: see {what}&apos;s original</span>
          </button>
        </p>
      ) : null}
      {!superseded ? (
        supersedeOpen ? (
          <ContributionForm
            recordId={recordId}
            replacing={c}
            onDone={hideSupersede}
            onSuperseded={() => {
              // The form's button is gone with the supersession; the item
              // itself, now marked superseded, takes focus.
              focusById(anchor(c.id));
            }}
          />
        ) : (
          <button ref={supersedeOpener} type="button" className="link-button" onClick={showSupersede}>
            Supersede<span className="visually-hidden"> this {contributionKindName(c.kind)}</span>
          </button>
        )
      ) : null}
    </li>
  );
}

/** ContributionForm adds a contribution, or, given one to replace, supersedes it with a corrected one. */
function ContributionForm({
  recordId,
  replacing,
  onDone,
  onSuperseded,
}: {
  recordId: string;
  replacing?: Contribution;
  onDone: () => void;
  onSuperseded?: () => void;
}) {
  const id = useId();
  const queryClient = useQueryClient();
  const add = useMutation(HorizonService.method.addContribution);
  const supersede = useMutation(HorizonService.method.supersedeContribution);
  const [kind, setKind] = useState<ContributionKind>(replacing?.kind ?? ContributionKind.FINDING);
  const [body, setBody] = useState(replacing?.body ?? "");
  const [tags, setTags] = useState(replacing?.tags.join(", ") ?? "");
  const [author, setAuthor] = useState("");
  const [authorKind, setAuthorKind] = useState<ActorKind>(ActorKind.PERSON);
  const [reason, setReason] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  const pending = add.isPending || supersede.isPending;

  const save = async () => {
    if (!body.trim()) return;
    setFailure(null);
    const draft = {
      kind,
      body,
      tags: tags
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean),
      // A correction keeps what the original cited, and its attribution
      // unless a new one is given.
      ...(author.trim()
        ? {
            provenance: {
              origin: replacing?.provenance?.origin,
              sources: replacing?.provenance?.sources ?? [],
              explanation: replacing?.provenance?.explanation ?? "",
              attributedTo: { name: author.trim(), kind: authorKind },
            },
          }
        : replacing?.provenance
          ? { provenance: replacing.provenance }
          : {}),
    };
    try {
      if (replacing) {
        await supersede.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation: { contributionId: replacing.id, replacement: draft, reason } });
        announce("Superseded. The earlier contribution stays visible.");
        onSuperseded?.();
      } else {
        await add.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation: { recordId, contribution: draft } });
        announce("Contribution added.");
      }
      await queryClient.invalidateQueries();
      onDone();
    } catch (err) {
      setFailure(failureOf(err));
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
      {replacing ? <p className="field-hint">The replacement is appended; the original stays visible as superseded.</p> : null}
      <div className="field">
        <label htmlFor={`${id}-kind`}>Kind</label>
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
              {contributionKindName(k)}
            </option>
          ))}
        </select>
      </div>
      <div className="field">
        <label htmlFor={`${id}-body`}>{replacing ? "Corrected text (Markdown, required)" : "Text (Markdown, required)"}</label>
        <textarea
          id={`${id}-body`}
          className="input"
          rows={4}
          required
          // The form opened to be written in.
          autoFocus
          value={body}
          onChange={(e) => {
            setBody(e.target.value);
          }}
        />
      </div>
      <div className="field">
        <label htmlFor={`${id}-tags`}>Tags, separated by commas</label>
        <input
          id={`${id}-tags`}
          className="input"
          value={tags}
          placeholder="mode:explore"
          onChange={(e) => {
            setTags(e.target.value);
          }}
        />
      </div>
      <div className="field">
        <label htmlFor={`${id}-author`}>
          {replacing ? "Attributed to (left empty, the original's attribution is kept)" : "Attributed to (optional; left empty, it is not stated)"}
        </label>
        <input
          id={`${id}-author`}
          className="input"
          value={author}
          onChange={(e) => {
            setAuthor(e.target.value);
          }}
        />
        <select
          aria-label="Who that is"
          className="input"
          value={String(authorKind)}
          disabled={!author.trim()}
          onChange={(e) => {
            const k = [ActorKind.PERSON, ActorKind.AGENT, ActorKind.UNKNOWN].find((x) => String(x) === e.target.value);
            if (k !== undefined) setAuthorKind(k);
          }}
        >
          <option value={String(ActorKind.PERSON)}>a person</option>
          <option value={String(ActorKind.AGENT)}>an agent</option>
          <option value={String(ActorKind.UNKNOWN)}>not known</option>
        </select>
      </div>
      {replacing ? (
        <div className="field">
          <label htmlFor={`${id}-reason`}>Why it is replaced (optional)</label>
          <input
            id={`${id}-reason`}
            className="input"
            value={reason}
            onChange={(e) => {
              setReason(e.target.value);
            }}
          />
        </div>
      ) : null}
      {failure ? (
        <p className="error-text" role="alert">
          Not saved: {failure.message}
        </p>
      ) : null}
      <div className="actions">
        <button type="submit" className="button primary" disabled={pending || !body.trim()}>
          {replacing ? "Supersede" : "Add contribution"}
        </button>
        <button type="button" className="link-button" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}
