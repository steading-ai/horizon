package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The contribution, decision, and assessment commands", Label(testsupport.DBLabel), func() {
	It("append, correct, and list historical records", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		goal := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Goal", "outcome": {"desired_condition": "x", "criteria": [{"id": "c1", "description": "one"}]}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)

		By("adding and correcting a contribution")
		added := dig(jsonOut(in.runIn(`{"mutation": {"record_id": "`+goal+`", "contribution": {"kind": "finding", "body": "First look", "tags": ["mode:explore"]}}}`, "contribution", "add", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "contribution", "id").(string)
		fixed := jsonOut(in.runIn(`{"mutation": {"contribution_id": "`+added+`", "replacement": {"kind": "finding", "body": "Second look"}, "reason": "Misread"}}`, "contribution", "supersede", "-f", "-", "-o", "json"))
		Expect(dig(fixed, "result", "resources", 0, "resource", "contribution", "supersedes_id")).To(Equal(added))
		listed := jsonOut(in.run("contribution", "list", "--record-id", goal, "--include-superseded", "-o", "json"))
		Expect(listed["contributions"]).To(HaveLen(2))
		Expect(dig(listed, "contributions", 0, "superseded_by_id")).NotTo(BeEmpty())

		By("recording a decision")
		dec := jsonOut(in.runIn(`{"mutation": {"decision": {"choice": "Go", "affected_record_ids": ["`+goal+`"], "decision_maker": {"name": "Someone"}}}}`, "decision", "record", "-f", "-", "-o", "json"))
		Expect(dig(dec, "result", "resources", 0, "resource", "decision", "choice")).To(Equal("Go"))
		Expect(dig(jsonOut(in.run("decision", "list", "--affected-record-id", goal, "-o", "json")), "decisions", 0, "choice")).To(Equal("Go"))

		By("recording an assessment and refusing an unknown criterion")
		as := jsonOut(in.runIn(`{"mutation": {"outcome_id": "`+goal+`", "assessment": {"as_of": "2026-05-01T00:00:00Z", "judgment": "partly_met", "observations": [{"criterion_id": "c1", "text": "half"}]}}}`, "assessment", "record", "-f", "-", "-o", "json"))
		Expect(dig(as, "result", "resources", 0, "resource", "assessment", "outcome_revision")).To(Equal("1"))
		bad := in.runIn(`{"mutation": {"outcome_id": "`+goal+`", "assessment": {"as_of": "2026-05-01T00:00:00Z", "judgment": "met", "observations": [{"criterion_id": "c9"}]}}}`, "assessment", "record", "-f", "-", "-o", "json")
		Expect(bad).To(gexec.Exit(1))
		Expect(string(bad.Err.Contents())).To(ContainSubstring("invalid_argument"))
		Expect(dig(jsonOut(in.run("assessment", "list", "--outcome-id", goal, "-o", "json")), "assessments", 0, "judgment")).To(Equal("partly_met"))
	})
})
