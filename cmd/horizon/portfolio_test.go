package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The portfolio and commitment commands", Label(testsupport.DBLabel), func() {
	It("activate, allocate, pause, and total a commitment through the conveniences", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		goal := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Goal", "outcome": {"desired_condition": "x"}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)
		c := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Invest", "commitment": {"target_id": "`+goal+`", "scope": "A month"}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)

		By("refusing activation without a basis")
		refused := in.run("commitment", "activate", c, "--expected-revision", "1", "-o", "json")
		Expect(refused).To(gexec.Exit(1))
		Expect(string(refused.Err.Contents())).To(ContainSubstring("missing_authority_basis"))

		By("activating with a basis given on stdin")
		decision := dig(jsonOut(in.runIn(`{"mutation": {"decision": {"choice": "Invest", "affected_record_ids": ["`+c+`"], "decision_maker": {"name": "Someone"}}}}`, "decision", "record", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "decision", "id").(string)
		active := jsonOut(in.runIn(`{"mutation": {"expected_revision": 1, "authority_basis": {"kind": "direct_decision", "explanation": "Decided", "decision_ids": ["`+decision+`"]}, "decision_maker": {"name": "Someone"}}}`,
			"commitment", "activate", c, "-f", "-", "-o", "json"))
		Expect(dig(active, "result", "resources", 0, "resource", "record", "commitment", "state")).To(Equal("active"))

		By("declaring allocations, which needs the basis again")
		allocated := jsonOut(in.runIn(`{"mutation": {"expected_revision": 2, "patch": {"commitment": {"allocations": [{"resource": "compute", "amount": "0.10", "unit": "tokens", "intent": "limit"}],
		  "authority_basis": {"kind": "direct_decision", "explanation": "Decided", "decision_ids": ["`+decision+`"]}}}, "update_mask": ["commitment.authority_basis"]}}`,
			"commitment", "allocations", c, "-f", "-", "-o", "json"))
		Expect(dig(allocated, "result", "resources", 0, "resource", "record", "commitment", "allocations", 0, "amount")).To(Equal("0.10"))

		By("showing the portfolio")
		p := jsonOut(in.run("portfolio", "show", "-o", "json"))
		Expect(dig(p, "totals", 0, "amount")).To(Equal("0.10"))
		Expect(dig(p, "totals", 0, "state")).To(Equal("active"))

		By("pausing, which moves its total")
		Expect(in.run("commitment", "pause", c, "--expected-revision", "3", "-o", "json")).To(gexec.Exit(0))
		Expect(dig(jsonOut(in.run("portfolio", "show", "-o", "json")), "totals", 0, "state")).To(Equal("paused"))

		By("fulfilling it, which leaves the default portfolio")
		Expect(in.run("commitment", "fulfil", c, "--expected-revision", "4", "-o", "json")).To(gexec.Exit(0))
		Expect(jsonOut(in.run("portfolio", "show", "-o", "json"))).NotTo(HaveKey("commitments"))
	})
})
