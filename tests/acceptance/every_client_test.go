package acceptance_test

import (
	"fmt"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("AC16 Operate through every supported client", Label(testsupport.DBLabel), func() {
	It("applies the same validations, revisions, and errors over the socket and a remote address, through the CLI, MCP, and Connect-RPC", func(ctx SpecContext) {
		d := deploy(ctx)
		host, laptop := d.host(), d.laptop()
		remoteAgent := d.mcpAgent(ctx, "remote-agent", d.tailnet)

		By("authoring across the clients: each kind of change, from whichever is at hand")
		area := created(laptop.json("", "area", "create", "--name", "Garden"), "area")
		goal := created(host.json(`{"mutation": {"record": {"title": "A garden that feeds the house", "area_ids": ["`+area+`"],
			"outcome": {"desired_condition": "Vegetables most of the year", "criteria": [{"id": "c1", "description": "Weeks with a harvest"}]}}}}`, "record", "create", "-f", "-"), "record")
		laptop.json(`{"mutation": {"record_id": "`+goal+`", "expected_revision": 1, "to": {"outcome": "pursuing"}}}`, "record", "transition", "-f", "-")
		inquiry := created(laptop.json("", "inquiry", "create", "--title", "Which beds get the most sun?", "--question", "Where?"), "record")
		host.json(`{"mutation": {"record_id": "`+inquiry+`", "expected_revision": 1, "area_ids": ["`+area+`"]}}`, "record", "set-areas", "-f", "-")
		laptop.json(`{"mutation": {"reference": {"uri": "skift:garden#4", "label": "The bed-building task"}}}`, "reference", "create", "-f", "-")
		host.json(`{"mutation": {"relation": {"kind": "informs", "source": {"type": "record", "id": "`+inquiry+`"}, "target": {"type": "record", "id": "`+goal+`"}}}}`, "relation", "create", "-f", "-")
		host.json(`{"mutation": {"record_id": "`+inquiry+`", "contribution": {"kind": "finding", "body": "The south beds get six hours."}}}`, "contribution", "add", "-f", "-")
		assessed := ok(ctx, remoteAgent, "record_assessment", map[string]any{"mutation": map[string]any{"outcome_id": goal,
			"assessment": map[string]any{"as_of": "2026-06-01T00:00:00Z", "judgment": "partly_met", "observations": []any{map[string]any{"criterion_id": "c1", "text": "Four weeks so far"}}}}})
		Expect(dig(assessed, "result", "resources", 0, "resource", "assessment", "judgment")).To(Equal("partly_met"))
		decision := created(laptop.json(`{"mutation": {"decision": {"choice": "Invest a season in the beds", "affected_record_ids": ["`+goal+`"], "decision_maker": {"name": "A gardener"}}}}`, "decision", "record", "-f", "-"), "decision")
		commitment := created(host.json(`{"mutation": {"record": {"title": "A season of bed-building", "commitment": {"target_id": "`+goal+`", "scope": "Three beds"}}}}`, "record", "create", "-f", "-"), "record")
		basis := `"authority_basis": {"kind": "direct_decision", "explanation": "Decided", "decision_ids": ["` + decision + `"]}`
		laptop.json(`{"mutation": {"expected_revision": 1, `+basis+`, "decision_maker": {"name": "A gardener"}}}`, "commitment", "activate", commitment, "-f", "-")
		allocated := host.json(`{"mutation": {"expected_revision": 2, "patch": {"commitment": {"allocations": [{"resource": "weekends", "amount": "6", "unit": "days", "intent": "limit"}], `+basis+`}}, "update_mask": ["commitment.authority_basis"]}}`,
			"commitment", "allocations", commitment, "-f", "-")
		Expect(dig(allocated, "result", "resources", 0, "resource", "record", "commitment", "allocations", 0, "amount")).To(Equal("6"))
		laptop.json(`{"mutation": {"subject_id": "`+goal+`", "scope": {"area_id": "`+area+`"}, "create_if_absent": {}, "horizon": "Now"}}`, "roadmap", "place", "-f", "-")

		By("inspecting the result through Connect-RPC over the remote address")
		cx, err := rpc(d.tailnet).GetContext(ctx, &horizonv1.GetContextRequest{Focus: []*horizonv1.ResourceRef{{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: goal}}})
		Expect(err).NotTo(HaveOccurred())
		Expect(cx.GetFocus()).To(HaveLen(1))
		Expect(cx.GetFocus()[0].GetRecord().GetOutcome().GetState()).To(Equal(horizonv1.OutcomeState_OUTCOME_STATE_PURSUING))
		Expect(cx.GetFocus()[0].GetRecord().GetAreaIds()).To(ConsistOf(area))
		portfolio := host.json("", "portfolio", "show")
		Expect(dig(portfolio, "totals", 0, "amount")).To(Equal("6"))
		roadmap := laptop.json("", "roadmap", "show", "--area", area)
		Expect(dig(roadmap, "entries", 0, "source")).To(Equal("exact"))

		By("recording who wrote each change, and through which client")
		changes := host.json("", "changes", "list", "--newest-first", "--page-size", "50")
		writers := map[string]string{}
		for _, c := range changes["changesets"].([]any) {
			writers[fmt.Sprint(dig(c, "procedure"))] = fmt.Sprintf("%v via %v", dig(c, "writer", "display_name"), dig(c, "client", "kind"))
		}
		Expect(writers).To(HaveKeyWithValue("AddContribution", "Acceptance person via cli"))
		Expect(writers).To(HaveKeyWithValue("RecordAssessment", "Laptop agent via mcp"))
		Expect(writers).To(HaveKeyWithValue("CreateArea", "Laptop agent via cli"))

		By("refusing a stale write the same way through every client")
		stale := `{"mutation": {"record_id": "` + goal + `", "expected_revision": 1, "patch": {"title": "Overwritten"}, "update_mask": ["title"]}}`
		viaHost := host.fail(stale, "record", "update", "-f", "-")
		viaLaptop := laptop.fail(stale, "record", "update", "-f", "-")
		viaMCP, isErr := tool(ctx, remoteAgent, "update_record", map[string]any{"mutation": map[string]any{"record_id": goal, "expected_revision": 1, "patch": map[string]any{"title": "Overwritten"}, "update_mask": []any{"title"}}})
		Expect(isErr).To(BeTrue())
		for _, e := range []map[string]any{viaLaptop, viaMCP} {
			Expect(e["code"]).To(Equal(viaHost["code"]))
			Expect(dig(e, "details", 0, "reason")).To(Equal(dig(viaHost, "details", 0, "reason")))
			Expect(dig(e, "details", 0, "current_revision")).To(Equal(dig(viaHost, "details", 0, "current_revision")))
		}
		Expect(viaHost["code"]).To(Equal("aborted"))
		Expect(dig(viaHost, "details", 0, "reason")).To(Equal("revision_conflict"))
		Expect(dig(viaHost, "details", 0, "current_revision")).To(Equal("2"))
		Expect(dig(host.json("", "record", "get", goal), "resource", "record", "title")).To(Equal("A garden that feeds the house"))

		By("refusing activation without a basis, whichever client asks")
		bare := created(laptop.json(`{"mutation": {"record": {"title": "Unfounded", "commitment": {"target_id": "`+goal+`", "scope": "Some"}}}}`, "record", "create", "-f", "-"), "record")
		Expect(dig(laptop.fail("", "commitment", "activate", bare, "--expected-revision", "1"), "details", 0, "reason")).To(Equal("missing_authority_basis"))
		refused, isErr := tool(ctx, remoteAgent, "transition_record", map[string]any{"mutation": map[string]any{"record_id": bare, "expected_revision": 1, "to": map[string]any{"commitment": "active"}}})
		Expect(isErr).To(BeTrue())
		Expect(dig(refused, "details", 0, "reason")).To(Equal("missing_authority_basis"))

		By("refusing a remote caller nobody mapped, rather than serving it")
		stranger := serveTailnet(ctx, d.url, "nSTRANGER")
		s := d.run("", "capabilities", "--address", stranger, "-o", "json")
		Expect(s.ExitCode()).To(Equal(1))
		Expect(string(s.Err.Contents())).To(ContainSubstring("unauthenticated"))

		// The faked tailnet above is the same handlers and interceptors, not
		// the binary's transport. The binary's own remote listener is its
		// loopback HTTP address, so the same checks run against it too.
		By("over the binary's loopback listener, untrusted: refused rather than served")
		addr := freeLoopback()
		d.restart("--http-address", addr)
		s = d.run("", "capabilities", "--address", "http://"+addr, "-o", "json")
		Expect(s.ExitCode()).To(Equal(1))
		Expect(string(s.Err.Contents())).To(ContainSubstring("unauthenticated"))

		By("trusted, the same writes, validations, and errors through the CLI and MCP at that address")
		addr = freeLoopback()
		d.restart("--http-address", addr, "--http-trusted")
		loopback := cli{d: d, address: "http://" + addr}
		viaLoopback := loopback.fail(stale, "record", "update", "-f", "-")
		Expect(viaLoopback["code"]).To(Equal(viaHost["code"]))
		Expect(dig(viaLoopback, "details", 0, "reason")).To(Equal("revision_conflict"))
		Expect(dig(viaLoopback, "details", 0, "current_revision")).To(Equal("2"))
		made := created(loopback.json("", "interest", "create", "--title", "Compost"), "record")
		Expect(dig(host.json("", "record", "get", made), "resource", "record", "title")).To(Equal("Compost"))
		loopAgent := d.mcpAgent(ctx, "loopback-agent", "http://"+addr)
		viaLoopMCP, isErr := tool(ctx, loopAgent, "update_record", map[string]any{"mutation": map[string]any{"record_id": goal, "expected_revision": 1, "patch": map[string]any{"title": "Overwritten"}, "update_mask": []any{"title"}}})
		Expect(isErr).To(BeTrue())
		Expect(dig(viaLoopMCP, "details", 0, "reason")).To(Equal("revision_conflict"))

		By("a write from another site's page is refused at that listener, and writes nothing")
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/horizon.v1.HorizonService/CreateArea",
			strings.NewReader(`{"idempotency_key": "planted", "mutation": {"name": "Planted"}}`))
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://elsewhere.example")
		res, err := http.DefaultClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Body.Close()).To(Succeed())
		Expect(res.StatusCode).To(Equal(http.StatusForbidden))
		names := []any{}
		for _, a := range host.json("", "area", "list")["areas"].([]any) {
			names = append(names, dig(a, "area", "name"))
		}
		Expect(names).NotTo(ContainElement("Planted"))
	})
})
