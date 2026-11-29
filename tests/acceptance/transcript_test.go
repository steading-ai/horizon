package acceptance_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// conversation is the example conversation's stated source.
const conversation = "https://example.invalid/horizon-demo/conversations/direction-change"

// demo reads a demo record by its external key, through MCP.
func demo(ctx context.Context, agent *mcp.ClientSession, key string) map[string]any {
	GinkgoHelper()
	out := ok(ctx, agent, "lookup_external_key", map[string]any{"type": "record", "namespace": "horizon.demo.v1", "key": key})
	r, isMap := dig(out, "resource", "record").(map[string]any)
	Expect(isMap).To(BeTrue(), "the demo record %s", key)
	return r
}

func revisionOf(r map[string]any) any { return dig(r, "meta", "revision") }

// cursor is a change-head cursor as a number.
func cursor(c any) int {
	GinkgoHelper()
	n, err := strconv.Atoi(fmt.Sprint(c))
	Expect(err).NotTo(HaveOccurred())
	return n
}

// sourcedObservations are a record's observations that cite a reference.
func sourcedObservations(ctx context.Context, agent *mcp.ClientSession, record string, reference any) []any {
	GinkgoHelper()
	var out []any
	list := ok(ctx, agent, "list_contributions", map[string]any{"record_id": record, "page_size": 100})
	all, _ := list["contributions"].([]any)
	for _, c := range all {
		if dig(c, "kind") == "observation" && dig(c, "provenance", "sources", 0, "reference_id") == reference {
			out = append(out, c)
		}
	}
	return out
}

// counts is how many records there are, and where the change log stands.
func counts(ctx context.Context, agent *mcp.ClientSession) (records int, head any) {
	GinkgoHelper()
	list := ok(ctx, agent, "list_records", map[string]any{"archive": "include", "page_size": 200})
	l, _ := list["records"].([]any)
	Expect(dig(list, "next_page_token")).To(BeNil(), "every record on one page")
	return len(l), dig(ok(ctx, agent, "get_change_head", map[string]any{}), "cursor")
}

var _ = Describe("AC08 Give a transcript to an external agent", Label(testsupport.DBLabel), func() {
	It("replays the documented tool sequence through MCP: one atomic, sourced ChangeSet, and an exact retry that adds nothing", func(ctx SpecContext) {
		d := deploy(ctx)
		d.host().json("", "demo", "seed")
		agent := d.mcpAgent(ctx, "transcript-agent", "")

		By("reading the context boundedly: search, key lookups, and the outcome's context")
		hits := ok(ctx, agent, "search", map[string]any{"query": "adoption", "page_size": 10})
		Expect(hits["hits"]).NotTo(BeEmpty())
		outcome, hosted, selfhost := demo(ctx, agent, "outcome-adoption"), demo(ctx, agent, "strategy-hosted"), demo(ctx, agent, "strategy-selfhost")
		commitment, inquiry, digest := demo(ctx, agent, "commitment-adoption"), demo(ctx, agent, "inquiry-direction"), demo(ctx, agent, "possibility-digest")
		narrative, recoverability := demo(ctx, agent, "outcome-narrative"), demo(ctx, agent, "outcome-recoverability")
		ok(ctx, agent, "get_context", map[string]any{"focus": []any{map[string]any{"type": "record", "id": outcome["id"]}}})
		Expect(dig(outcome, "outcome", "criteria", 0, "id")).To(Equal("criterion-users"))
		Expect(dig(commitment, "commitment", "target_id")).To(Equal(hosted["id"]))
		records, before := counts(ctx, agent)

		By("applying Scenario A as one ChangeSet, citing the conversation")
		source := func(locator string) map[string]any {
			return map[string]any{"origin": "direct_statement", "sources": []any{map[string]any{"reference_id": "conversation", "locator": locator}}}
		}
		request := map[string]any{
			"idempotency_key": "transcript-scenario-a",
			"rationale":       "The person revised the adoption direction in the example conversation.",
			"mutations": []any{
				map[string]any{"create_reference": map[string]any{"alias": "conversation", "reference": map[string]any{"uri": conversation, "label": "Conversation: revising direction"}}},
				map[string]any{"record_decision": map[string]any{"alias": "revision", "decision": map[string]any{
					"choice":              "Aim for three independently operated deployments, select self-hosting, and retarget the adoption investment to it",
					"rationale":           "One successful deployment means someone can follow the instructions and operate it without the creator doing the setup.",
					"affected_record_ids": []any{outcome["id"], selfhost["id"], hosted["id"], commitment["id"]},
					"decision_maker":      map[string]any{"name": "demo-person", "kind": "person"},
					"provenance":          source("A1, A2"),
				}}},
				map[string]any{"update_record": map[string]any{"record_id": outcome["id"], "expected_revision": revisionOf(outcome),
					"patch": map[string]any{"outcome": map[string]any{"criteria": []any{map[string]any{"id": "criterion-deployments",
						"description": "Independently operated deployments, set up without the creator.", "unit": "deployments",
						"target": map[string]any{"operator": "gte", "decimal_value": "3"}}}}},
					"update_mask": []any{"outcome.criteria"}}},
				map[string]any{"transition_record": map[string]any{"record_id": selfhost["id"], "expected_revision": revisionOf(selfhost), "to": map[string]any{"strategy": "selected"}}},
				map[string]any{"transition_record": map[string]any{"record_id": hosted["id"], "expected_revision": revisionOf(hosted), "to": map[string]any{"strategy": "proposed"}}},
				map[string]any{"update_record": map[string]any{"record_id": commitment["id"], "expected_revision": revisionOf(commitment),
					"patch": map[string]any{"commitment": map[string]any{"target_id": selfhost["id"], "authority_basis": map[string]any{
						"kind": "direct_decision", "explanation": "The person's direction in the conversation.", "decision_ids": []any{"revision"}}}},
					"update_mask": []any{"commitment.target_id", "commitment.authority_basis"}}},
				map[string]any{"add_contribution": map[string]any{"record_id": inquiry["id"], "contribution": map[string]any{"kind": "observation",
					"body":       "A large overview with every idea on it makes it harder to see what one is currently trying to achieve; an area-scoped view of current outcomes serves that moment better. That is no reason to delete the ideas.",
					"provenance": source("A5")}}},
				map[string]any{"create_relation": map[string]any{"relation": map[string]any{"kind": "relates_to",
					"source": map[string]any{"type": "record", "id": digest["id"]}, "target": map[string]any{"type": "record", "id": inquiry["id"]}}}},
			},
		}
		// The same request, without its key, validates first and writes nothing.
		validation := map[string]any{}
		for k, v := range request {
			if k != "idempotency_key" {
				validation[k] = v
			}
		}
		checked := ok(ctx, agent, "validate_change_set", validation)
		Expect(checked["valid"]).To(BeTrue())
		_, unmoved := counts(ctx, agent)
		Expect(unmoved).To(Equal(before))
		applied := ok(ctx, agent, "apply_change_set", request)
		after, head := counts(ctx, agent)
		Expect(after).To(Equal(records), "the conversation adds no record: a reference, a decision, a contribution, and a relation are not records")
		Expect(cursor(head)).To(Equal(cursor(before)+1), "exactly one ChangeSet")

		By("finding every step of it written, each sourced to the conversation")
		refs := ok(ctx, agent, "list_references", map[string]any{"uri": conversation})
		Expect(refs["references"]).To(HaveLen(1))
		reference := dig(refs, "references", 0, "id")
		decisions := ok(ctx, agent, "list_decisions", map[string]any{"affected_record_id": outcome["id"]})
		var decision any
		for _, dd := range decisions["decisions"].([]any) {
			if strings.HasPrefix(fmt.Sprint(dig(dd, "choice")), "Aim for three independently operated deployments") {
				decision = dd
			}
		}
		Expect(decision).NotTo(BeNil(), "the person's decision")
		Expect(dig(decision, "affected_record_ids")).To(ConsistOf(outcome["id"], selfhost["id"], hosted["id"], commitment["id"]))
		Expect(dig(decision, "decision_maker", "name")).To(Equal("demo-person"))
		Expect(dig(decision, "provenance", "sources", 0, "reference_id")).To(Equal(reference))
		Expect(dig(decision, "provenance", "sources", 0, "locator")).To(Equal("A1, A2"))
		Expect(dig(demo(ctx, agent, "commitment-adoption"), "commitment", "authority_basis", "decision_ids", 0)).To(Equal(dig(decision, "id")))
		observation := sourcedObservations(ctx, agent, fmt.Sprint(inquiry["id"]), reference)
		Expect(observation).To(HaveLen(1), "the A5 observation, sourced to the conversation")
		Expect(dig(observation[0], "provenance", "sources", 0, "locator")).To(Equal("A5"))
		related := ok(ctx, agent, "list_relations", map[string]any{"endpoint": map[string]any{"type": "record", "id": digest["id"]}})
		var linked bool
		for _, r := range related["relations"].([]any) {
			// relates_to is symmetric, so either end may be the inquiry.
			ends := []any{dig(r, "source", "id"), dig(r, "target", "id")}
			linked = linked || (dig(r, "kind") == "relates_to" && (ends[0] == inquiry["id"] || ends[1] == inquiry["id"]))
		}
		Expect(linked).To(BeTrue(), "the digest is related to the direction inquiry")

		By("leaving the state the conversation asked for")
		// What the sequence changed, the service changed exactly; what the
		// conversation said to leave alone, the sequence leaves out, and these
		// checks hold the replay to that, rather than prove the service would
		// refuse it.
		revised := demo(ctx, agent, "outcome-adoption")
		Expect(dig(revised, "outcome", "criteria", 0, "id")).To(Equal("criterion-deployments"))
		Expect(dig(revised, "outcome", "criteria")).To(HaveLen(1))
		Expect(dig(revised, "outcome", "target_date")).To(Equal(dig(outcome, "outcome", "target_date")))
		earlier := ok(ctx, agent, "get_resource", map[string]any{"ref": map[string]any{"type": "record", "id": outcome["id"]}, "revision": revisionOf(outcome)})
		Expect(dig(earlier, "resource", "record", "outcome", "criteria", 0, "id")).To(Equal("criterion-users"), "the earlier criterion stays in its revision")
		Expect(dig(demo(ctx, agent, "strategy-selfhost"), "strategy", "state")).To(Equal("selected"))
		Expect(dig(demo(ctx, agent, "strategy-hosted"), "strategy", "state")).To(Equal("proposed"))
		retargeted := demo(ctx, agent, "commitment-adoption")
		Expect(dig(retargeted, "commitment", "state")).To(Equal("active"))
		Expect(dig(retargeted, "commitment", "target_id")).To(Equal(selfhost["id"]))
		Expect(dig(retargeted, "commitment", "allocations")).To(Equal(dig(commitment, "commitment", "allocations")), "the token limit is kept")
		Expect(dig(demo(ctx, agent, "possibility-digest"), "possibility", "state")).To(Equal("open"), "enthusiasm is not an investment")
		Expect(revisionOf(demo(ctx, agent, "outcome-narrative"))).To(Equal(revisionOf(narrative)))
		Expect(revisionOf(demo(ctx, agent, "outcome-recoverability"))).To(Equal(revisionOf(recoverability)))
		island := ok(ctx, agent, "search", map[string]any{"query": "island"})
		Expect(island["hits"]).To(BeNil(), "the joke is not recorded")
		for _, c := range ok(ctx, agent, "list_records", map[string]any{"kinds": []any{"commitment"}, "archive": "include", "page_size": 200})["records"].([]any) {
			Expect(dig(c, "commitment", "target_id")).NotTo(Equal(digest["id"]), "nothing commits to the digest")
		}

		By("retrying the same request under the same key, as after a lost response")
		replayed := ok(ctx, agent, "apply_change_set", request)
		Expect(replayed).To(Equal(applied))
		again, headAgain := counts(ctx, agent)
		Expect(again).To(Equal(after))
		Expect(headAgain).To(Equal(head), "no ChangeSet is added")

		By("on a new pass, finding the first pass's work by its source, since idempotency deduplicates requests, not meaning")
		found := ok(ctx, agent, "list_references", map[string]any{"uri": conversation})
		Expect(dig(found, "references", 0, "id")).To(Equal(reference))
		Expect(sourcedObservations(ctx, agent, fmt.Sprint(inquiry["id"]), reference)).To(HaveLen(1), "the first pass's observation is discoverable by its source")
		// Writing the same observation again under a new key is a new
		// request: it is recorded again, not merged into the first.
		ok(ctx, agent, "add_contribution", map[string]any{"idempotency_key": "transcript-second-pass", "mutation": map[string]any{"record_id": inquiry["id"], "contribution": map[string]any{
			"kind": "observation", "body": "A large overview makes it harder to see current direction.",
			"provenance": map[string]any{"origin": "direct_statement", "sources": []any{map[string]any{"reference_id": reference, "locator": "A5"}}}}}})
		Expect(sourcedObservations(ctx, agent, fmt.Sprint(inquiry["id"]), reference)).To(HaveLen(2))
		Expect(ok(ctx, agent, "list_references", map[string]any{"uri": conversation})["references"]).To(HaveLen(1))
	})

	It("lets a playful or undecided conversation change nothing, and does not demand a record as proof", func(ctx SpecContext) {
		d := deploy(ctx)
		d.host().json("", "demo", "seed")
		agent := d.mcpAgent(ctx, "transcript-agent", "")
		records, head := counts(ctx, agent)

		// Whether to write anything is the agent's judgement (horizon#31).
		// What the service owes it is that reading, and checking a change
		// before deciding against it, record nothing.
		By("Scenario B: reading the context and checking a change, then deciding against it")
		ok(ctx, agent, "search", map[string]any{"query": "cottage"})
		ok(ctx, agent, "get_context", map[string]any{})
		checked := ok(ctx, agent, "validate_change_set", map[string]any{"mutations": []any{
			map[string]any{"create_record": map[string]any{"record": map[string]any{"title": "A cottage that rearranges itself", "possibility": map[string]any{}}}}}})
		Expect(checked["valid"]).To(BeTrue())
		By("Scenario C: the digest stays a possibility, with nothing committed to it")
		digest := demo(ctx, agent, "possibility-digest")
		Expect(dig(digest, "possibility", "state")).To(Equal("open"))
		ok(ctx, agent, "traverse", map[string]any{"start": []any{map[string]any{"type": "record", "id": digest["id"]}}, "max_depth": 1})

		after, headAfter := counts(ctx, agent)
		Expect(after).To(Equal(records))
		Expect(headAfter).To(Equal(head))
	})
})
