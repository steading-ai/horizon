package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The reference, relation, and lookup commands", Label(testsupport.DBLabel), func() {
	It("record sources, link records, look them up, and retract a link", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))

		By("creating a reference from stdin, with an external key")
		ref := dig(jsonOut(in.runIn(`{"mutation": {"reference": {"uri": "https://example.invalid/notes", "label": "Notes", "excerpt": "A line worth keeping.",
		  "external_keys": [{"namespace": "spec", "key": "notes"}]}}}`, "reference", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "reference").(map[string]any)
		refID := ref["id"].(string)

		By("listing and updating it")
		listed := jsonOut(in.run("reference", "list", "--uri", "https://example.invalid/notes", "-o", "json"))
		Expect(dig(listed, "references", 0, "id")).To(Equal(refID))
		updated := jsonOut(in.runIn(`{"mutation": {"reference_id": "`+refID+`", "expected_revision": 1, "patch": {"label": "Field notes"}, "update_mask": ["label"]}}`, "reference", "update", "-f", "-", "-o", "json"))
		Expect(dig(updated, "result", "resources", 0, "resource", "reference", "label")).To(Equal("Field notes"))

		By("looking it up by namespace, key, and type")
		found := jsonOut(in.run("lookup", "reference", "spec", "notes", "-o", "json"))
		Expect(dig(found, "resource", "reference", "id")).To(Equal(refID))

		By("linking two outcomes")
		a := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "First", "outcome": {"desired_condition": "x"}}}}`, "record", "create", "-f", "-", "-o", "json")), "result", "resources", 0, "resource", "record", "id").(string)
		b := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Second", "outcome": {"desired_condition": "x"}}}}`, "record", "create", "-f", "-", "-o", "json")), "result", "resources", 0, "resource", "record", "id").(string)
		rel := dig(jsonOut(in.runIn(`{"mutation": {"relation": {"kind": "precedes", "source": {"type": "record", "id": "`+a+`"}, "target": {"type": "record", "id": "`+b+`"}, "rationale": "Order matters"}}}`, "relation", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "relation").(map[string]any)
		Expect(rel["kind"]).To(Equal("precedes"))
		relID := rel["id"].(string)

		By("refusing the reverse, which would cycle")
		refused := in.runIn(`{"mutation": {"relation": {"kind": "precedes", "source": {"type": "record", "id": "`+b+`"}, "target": {"type": "record", "id": "`+a+`"}}}}`, "relation", "create", "-f", "-", "-o", "json")
		Expect(refused).To(gexec.Exit(1))
		Expect(string(refused.Err.Contents())).To(ContainSubstring("cycle"))

		By("listing at an endpoint")
		rels := jsonOut(in.runIn(`{"endpoint": {"type": "record", "id": "`+a+`"}}`, "relation", "list", "-f", "-", "-o", "json"))
		Expect(dig(rels, "relations", 0, "id")).To(Equal(relID))

		By("removing it, with a reason")
		removed := jsonOut(in.run("relation", "remove", relID, "--expected-revision", "1", "--reason", "Order did not matter", "-o", "json"))
		Expect(dig(removed, "result", "resources", 0, "resource", "relation", "removed")).To(BeTrue())
		gone := jsonOut(in.runIn(`{"endpoint": {"type": "record", "id": "`+a+`"}}`, "relation", "list", "-f", "-", "-o", "json"))
		Expect(gone).NotTo(HaveKey("relations"), "an empty list is absent from JSON")
		Expect(gone["removed_excluded"]).To(BeTrue())
	})
})
