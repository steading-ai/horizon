package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The record commands", Label(testsupport.DBLabel), func() {
	It("create, read, edit, transition, organize, adopt, archive, restore, and list records", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		area := dig(jsonOut(in.run("area", "create", "--name", "Home", "-o", "json")), "result", "resources", 0, "resource", "area", "id").(string)

		By("creating a possibility and an outcome from stdin")
		poss := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Could", "possibility": {}}}}`, "record", "create", "--file", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record").(map[string]any)
		Expect(poss["kind"]).To(Equal("possibility"))
		Expect(dig(poss, "possibility", "state")).To(Equal("open"))
		possID := poss["id"].(string)
		goal := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Goal", "outcome": {"desired_condition": "Done"}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record").(map[string]any)
		Expect(dig(goal, "outcome", "mode")).To(Equal("achieve"))
		goalID := goal["id"].(string)

		By("reading one back")
		got := jsonOut(in.run("record", "get", goalID, "-o", "json"))
		Expect(dig(got, "resource", "record", "title")).To(Equal("Goal"))

		By("updating through a mask")
		updated := jsonOut(in.runIn(`{"mutation": {"record_id": "`+goalID+`", "expected_revision": 1, "patch": {"body": "Why it matters"}, "update_mask": ["body"]}}`, "record", "update", "-f", "-", "-o", "json"))
		Expect(dig(updated, "result", "resources", 0, "resource", "record", "body")).To(Equal("Why it matters"))

		By("transitioning, with a reason")
		moved := jsonOut(in.runIn(`{"mutation": {"record_id": "`+goalID+`", "expected_revision": 2, "to": {"outcome": "pursuing"}, "reason": "Started"}}`, "record", "transition", "-f", "-", "-o", "json"))
		Expect(dig(moved, "result", "resources", 0, "resource", "record", "outcome", "state")).To(Equal("pursuing"))

		By("refusing a transition the lifecycle does not permit, with the allowed states")
		refused := in.runIn(`{"mutation": {"record_id": "`+possID+`", "expected_revision": 1, "to": {"possibility": "adopted"}}}`, "record", "transition", "-f", "-", "-o", "json")
		Expect(refused).To(gexec.Exit(1))
		Expect(string(refused.Err.Contents())).To(ContainSubstring("missing_adoption_target"))

		By("organizing it into an area with flags")
		set := jsonOut(in.run("record", "set-areas", goalID, "--expected-revision", "3", "--area-ids", area, "-o", "json"))
		Expect(dig(set, "result", "resources", 0, "resource", "record", "area_ids", 0)).To(Equal(area))

		By("adopting the possibility as the outcome")
		adopted := jsonOut(in.run("record", "adopt", possID, "--expected-revision", "1", "--target-ids", goalID, "--reason", "Worth it", "-o", "json"))
		Expect(dig(adopted, "result", "resources", 0, "resource", "record", "possibility", "state")).To(Equal("adopted"))
		Expect(dig(adopted, "result", "resources", 0, "resource", "record", "id")).To(Equal(possID))

		By("archiving and restoring")
		Expect(in.run("record", "archive", possID, "--expected-revision", "2", "-o", "json")).To(gexec.Exit(0))
		listed := jsonOut(in.run("record", "list", "-o", "json"))
		Expect(listed["records"]).To(HaveLen(1))
		Expect(listed["archived_excluded"]).To(BeTrue())
		all := jsonOut(in.run("record", "list", "--archive", "include", "-o", "json"))
		Expect(all["records"]).To(HaveLen(2))
		Expect(in.run("record", "restore", possID, "--expected-revision", "3", "-o", "json")).To(gexec.Exit(0))

		By("listing by scope, kind, and state")
		scoped := jsonOut(in.run("record", "list", "--area", area, "--descendants", "-o", "json"))
		Expect(scoped["records"]).To(HaveLen(1))
		Expect(dig(scoped, "records", 0, "id")).To(Equal(goalID))
		kinds := jsonOut(in.run("record", "list", "--kinds", "possibility", "-o", "json"))
		Expect(dig(kinds, "records", 0, "id")).To(Equal(possID))
		states := jsonOut(in.runIn(`{"states": [{"outcome": "pursuing"}]}`, "record", "list", "-f", "-", "-o", "json"))
		Expect(states["records"]).To(HaveLen(1))
		Expect(dig(states, "records", 0, "id")).To(Equal(goalID))
	})
})
