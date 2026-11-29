import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";

import { Markdown } from "../../components/Markdown";
import { ActorKind, type Decision, type Record as RecordMessage } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";
import { failureOf, type Failure } from "../../lib/errors";
import { isoOf, when } from "../../lib/format";
import { announce } from "../../shell/announce";
import { SourceLabel } from "./Provenance";
import { actorText, dayOf, focusById, useFormToggle } from "./support";
import { RecordLink } from "./useRecord";

const anchor = (id: string) => `decision-${id}`;

function goTo(id: string) {
  const el = document.getElementById(anchor(id));
  el?.scrollIntoView({ block: "nearest" });
  el?.focus();
}

/**
 * Decisions lists the recorded choices that concern a record, with who
 * made them, why, on what basis, and what replaced them; and records a
 * new one. A decision is a record of a choice, kept even when superseded
 * (docs/domain-model.md §7).
 */
export function Decisions({ record }: { record: RecordMessage }) {
  const list = useQuery(HorizonService.method.listDecisions, { affectedRecordId: record.id, includeSuperseded: true, pageSize: 200 });
  const { open: addOpen, opener: addOpener, show: showAdd, hide: hideAdd } = useFormToggle();
  const all = list.data?.decisions ?? [];
  return (
    <section className="detail-section" aria-labelledby="decisions-heading">
      <div className="section-head">
        <h3 id="decisions-heading">Decisions</h3>
        {!addOpen ? (
          <button ref={addOpener} type="button" className="link-button" onClick={showAdd}>
            Record a decision
          </button>
        ) : null}
      </div>
      {addOpen ? <DecisionForm record={record} onDone={hideAdd} /> : null}
      {list.data && all.length === 0 ? <p className="muted">No decision concerns this record.</p> : null}
      <ul className="plain-list">
        {all.map((d) => (
          <DecisionItem key={d.id} decision={d} record={record} />
        ))}
      </ul>
      {list.data?.nextPageToken ? (
        <p className="truncated">
          The first 200 decisions are shown. The CLI&apos;s <code>horizon decision list</code> pages through them all.
        </p>
      ) : null}
    </section>
  );
}

function DecisionItem({ decision: d, record }: { decision: Decision; record: RecordMessage }) {
  const { open: supersedeOpen, opener: supersedeOpener, show: showSupersede, hide: hideSupersede } = useFormToggle();
  const superseded = d.supersededById !== "";
  const others = d.affectedRecordIds.filter((id) => id !== record.id);
  return (
    <li id={anchor(d.id)} tabIndex={-1} className={superseded ? "decision superseded" : "decision"}>
      {superseded ? (
        <p className="row-fact">
          <span className="state">superseded</span>{" "}
          <button type="button" className="link-button" onClick={() => { goTo(d.supersededById); }}>
            See the decision that replaced it<span className="visually-hidden">: {d.choice}</span>
          </button>
        </p>
      ) : null}
      <p className="row-head decision-choice">{d.choice}</p>
      {d.rationale ? <Markdown text={d.rationale} /> : null}
      <p className="row-fact muted">
        Decided by {actorText(d.decisionMaker)}
        {d.decidedAt ? (
          <>
            {" on "}
            <time dateTime={isoOf(d.decidedAt)}>{dayOf(d.decidedAt)}</time>
          </>
        ) : null}
        , recorded <time dateTime={isoOf(d.meta?.createdAt)}>{when(d.meta?.createdAt)}</time>
      </p>
      {others.length > 0 ? (
        <p className="row-fact">
          <span className="fact-label">Also concerns:</span>{" "}
          {others.map((id, i) => (
            <span key={id}>
              {i > 0 ? "; " : ""}
              <RecordLink id={id} />
            </span>
          ))}
        </p>
      ) : null}
      {d.provenance && d.provenance.sources.length > 0 ? (
        <ul className="plain-list sources">
          {d.provenance.sources.map((s, i) => (
            <li key={`${String(i)}:${s.referenceId}:${s.locator}`}>
              Basis: <SourceLabel id={s.referenceId} locator={s.locator} />
            </li>
          ))}
        </ul>
      ) : (
        <p className="row-fact muted">No source basis is cited.</p>
      )}
      {d.supersedesId ? (
        <p className="row-fact">
          <button type="button" className="link-button" onClick={() => { goTo(d.supersedesId); }}>
            Replaces an earlier decision<span className="visually-hidden">: see the original of {d.choice}</span>
          </button>
        </p>
      ) : null}
      {!superseded ? (
        supersedeOpen ? (
          <DecisionForm
            record={record}
            replacing={d}
            onDone={hideSupersede}
            onSuperseded={() => {
              focusById(anchor(d.id));
            }}
          />
        ) : (
          <button ref={supersedeOpener} type="button" className="link-button" onClick={showSupersede}>
            Supersede<span className="visually-hidden"> this decision</span>
          </button>
        )
      ) : null}
    </li>
  );
}

/** DecisionForm records a decision about the record, or supersedes one with a revised choice. */
function DecisionForm({
  record,
  replacing,
  onDone,
  onSuperseded,
}: {
  record: RecordMessage;
  replacing?: Decision;
  onDone: () => void;
  onSuperseded?: () => void;
}) {
  const id = useId();
  const queryClient = useQueryClient();
  const recordIt = useMutation(HorizonService.method.recordDecision);
  const supersede = useMutation(HorizonService.method.supersedeDecision);
  const [choice, setChoice] = useState(replacing?.choice ?? "");
  const [rationale, setRationale] = useState(replacing?.rationale ?? "");
  const [maker, setMaker] = useState(replacing?.decisionMaker?.name ?? "");
  const [makerKind, setMakerKind] = useState<ActorKind>(replacing?.decisionMaker?.kind ?? ActorKind.PERSON);
  const [decided, setDecided] = useState("");
  const [reason, setReason] = useState("");
  const [failure, setFailure] = useState<Failure | null>(null);
  const pending = recordIt.isPending || supersede.isPending;

  const save = async () => {
    if (!choice.trim()) return;
    setFailure(null);
    const draft = {
      choice: choice.trim(),
      rationale,
      affectedRecordIds: replacing ? replacing.affectedRecordIds : [record.id],
      ...(maker.trim() ? { decisionMaker: { name: maker.trim(), kind: makerKind } } : {}),
      ...(decided ? { decidedAt: timestampFromDate(new Date(`${decided}T00:00:00`)) } : {}),
      // A revised decision keeps the basis the original cited.
      ...(replacing?.provenance ? { provenance: replacing.provenance } : {}),
    };
    try {
      if (replacing) {
        await supersede.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation: { decisionId: replacing.id, replacement: draft, reason } });
        announce("Decision superseded. The earlier one stays visible.");
        onSuperseded?.();
      } else {
        await recordIt.mutateAsync({ idempotencyKey: crypto.randomUUID(), mutation: { decision: draft } });
        announce("Decision recorded.");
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
      {replacing ? <p className="field-hint">The revised decision is recorded beside the original, which stays visible as superseded.</p> : null}
      <div className="field">
        <label htmlFor={`${id}-choice`}>Choice (required)</label>
        <input
          id={`${id}-choice`}
          className="input"
          required
          // The form opened to be filled in.
          autoFocus
          value={choice}
          onChange={(e) => {
            setChoice(e.target.value);
          }}
        />
      </div>
      <div className="field">
        <label htmlFor={`${id}-rationale`}>Rationale (Markdown)</label>
        <textarea
          id={`${id}-rationale`}
          className="input"
          rows={3}
          value={rationale}
          onChange={(e) => {
            setRationale(e.target.value);
          }}
        />
      </div>
      <div className="field">
        <label htmlFor={`${id}-maker`}>Decision-maker (left empty, it is not stated)</label>
        <input
          id={`${id}-maker`}
          className="input"
          value={maker}
          onChange={(e) => {
            setMaker(e.target.value);
          }}
        />
        <select
          aria-label="Who that is"
          className="input"
          value={String(makerKind)}
          disabled={!maker.trim()}
          onChange={(e) => {
            const k = [ActorKind.PERSON, ActorKind.AGENT, ActorKind.UNKNOWN].find((x) => String(x) === e.target.value);
            if (k !== undefined) setMakerKind(k);
          }}
        >
          <option value={String(ActorKind.PERSON)}>a person</option>
          <option value={String(ActorKind.AGENT)}>an agent</option>
          <option value={String(ActorKind.UNKNOWN)}>not known</option>
        </select>
      </div>
      <div className="field">
        <label htmlFor={`${id}-decided`}>Decided on</label>
        <input
          id={`${id}-decided`}
          className="input"
          type="date"
          value={decided}
          onChange={(e) => {
            setDecided(e.target.value);
          }}
        />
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
          Not recorded: {failure.message}
        </p>
      ) : null}
      <div className="actions">
        <button type="submit" className="button primary" disabled={pending || !choice.trim()}>
          {replacing ? "Supersede" : "Record decision"}
        </button>
        <button type="button" className="link-button" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}
