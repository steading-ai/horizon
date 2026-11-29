package acceptance_test

import (
	"os/exec"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("AC14 Keep concurrent and repeated edits safe", Label(testsupport.DBLabel), func() {
	It("refuses stale writes, applies a failed ChangeSet not at all, replays exactly, and keeps that through a restart", func(ctx SpecContext) {
		d := deploy(ctx)
		host, laptop := d.host(), d.laptop()
		goal := created(host.json("", "outcome", "create", "--title", "Keep the cellar dry", "--desired-condition", "No damp"), "record")

		By("two clients read revision 1; one saves, and the other's stale update is refused with the current revision")
		host.json(`{"mutation": {"record_id": "`+goal+`", "expected_revision": 1, "patch": {"body": "Checked in spring."}, "update_mask": ["body"]}}`, "record", "update", "-f", "-")
		stale := laptop.fail(`{"mutation": {"record_id": "`+goal+`", "expected_revision": 1, "patch": {"title": "Overwritten"}, "update_mask": ["title"]}}`, "record", "update", "-f", "-")
		Expect(dig(stale, "details", 0, "reason")).To(Equal("revision_conflict"))
		Expect(dig(stale, "details", 0, "current_revision")).To(Equal("2"))
		Expect(dig(host.json("", "record", "get", goal), "resource", "record", "title")).To(Equal("Keep the cellar dry"))

		By("a ChangeSet with a new record, a relation to it by its local name, and a stale update applies nothing")
		before := dig(host.json("", "changes", "head"), "cursor")
		failed := host.fail(`{"idempotency_key": "atomic-1", "mutations": [
			{"create_record": {"alias": "fresh", "record": {"title": "Ventilate the cellar", "strategy": {"approach": "A fan"}}}},
			{"create_relation": {"relation": {"kind": "advances", "source": {"type": "record", "id": "fresh"}, "target": {"type": "record", "id": "`+goal+`"}}}},
			{"update_record": {"record_id": "`+goal+`", "expected_revision": 1, "patch": {"title": "Stale"}, "update_mask": ["title"]}}]}`, "changes", "apply", "-f", "-")
		Expect(dig(failed, "details", 0, "reason")).To(Equal("revision_conflict"))
		Expect(dig(host.json("", "changes", "head"), "cursor")).To(Equal(before), "no ChangeSet")
		Expect(dig(host.json("", "search", "--query", "Ventilate"), "hits")).To(BeNil(), "no partial create")
		Expect(dig(host.json("", "relation", "list", "--type", "record", "--id", goal), "relations")).To(BeNil(), "no partial relation")
		outside := host.fail(`{"mutation": {"relation": {"kind": "advances", "source": {"type": "record", "id": "fresh"}, "target": {"type": "record", "id": "`+goal+`"}}}}`, "relation", "create", "-f", "-")
		Expect(dig(outside, "details", 0, "reason")).To(Equal("invalid_alias"), "a local name means nothing outside the request that declared it")
		Expect(dig(outside, "details", 0, "field_path")).To(Equal("relation.source.id"))

		By("an exact retry returns the original result; the same key with a different payload is refused")
		request := `{"idempotency_key": "contribution-1", "mutation": {"record_id": "` + goal + `", "contribution": {"kind": "observation", "body": "Damp in the north corner."}}}`
		first := host.json(request, "contribution", "add", "-f", "-")
		head := dig(host.json("", "changes", "head"), "cursor")
		Expect(host.json(request, "contribution", "add", "-f", "-")).To(Equal(first))
		Expect(dig(host.json("", "changes", "head"), "cursor")).To(Equal(head))
		reused := host.fail(strings.Replace(request, "north", "south", 1), "contribution", "add", "-f", "-")
		Expect(dig(reused, "details", 0, "reason")).To(Equal("idempotency_key_reused"))

		By("an independent append is not blocked by a body edit made after it was read")
		host.json(`{"mutation": {"record_id": "`+goal+`", "expected_revision": 2, "patch": {"body": "Checked in autumn."}, "update_mask": ["body"]}}`, "record", "update", "-f", "-")
		laptop.json(`{"mutation": {"record_id": "`+goal+`", "contribution": {"kind": "observation", "body": "The fan helps."}}}`, "contribution", "add", "-f", "-")

		By("after a restart, the replay still returns the original result, and the history is whole")
		d.restart()
		Expect(host.json(request, "contribution", "add", "-f", "-")).To(Equal(first))
		history := host.json("", "history", "--type", "record", "--id", goal)
		Expect(history["entries"]).To(HaveLen(3), "created, then two body edits")
	})
})

var _ = Describe("AC11 Work across horizon and skift", Label(testsupport.DBLabel), func() {
	It("depends on no skift code, and keeps working with skift references while no skift exists", func(ctx SpecContext) {
		By("building without any skift package")
		out, err := exec.CommandContext(ctx, "go", "list", "-deps", "-f", "{{.ImportPath}}", "github.com/steading-ai/horizon/cmd/horizon").Output()
		Expect(err).NotTo(HaveOccurred())
		Expect(string(out)).NotTo(ContainSubstring("steading-ai/skift"))

		By("creating, reading, editing, and searching with skift URIs, against an instance with no skift anywhere")
		d := deploy(ctx)
		host := d.host()
		goal := created(host.json("", "outcome", "create", "--title", "Ship the release", "--desired-condition", "Released"), "record")
		ref := created(host.json(`{"mutation": {"reference": {"uri": "skift:release#12", "label": "The release work order"}}}`, "reference", "create", "-f", "-"), "reference")
		host.json(`{"mutation": {"relation": {"kind": "informs", "source": {"type": "reference", "id": "`+ref+`"}, "target": {"type": "record", "id": "`+goal+`"}}}}`, "relation", "create", "-f", "-")
		host.json(`{"mutation": {"record_id": "`+goal+`", "contribution": {"kind": "finding", "body": "The work order reports done; the outcome is not yet established.",
			"provenance": {"origin": "agent_interpretation", "sources": [{"reference_id": "`+ref+`"}]}}}}`, "contribution", "add", "-f", "-")
		host.json(`{"mutation": {"record_id": "`+goal+`", "expected_revision": 1, "to": {"outcome": "pursuing"}}}`, "record", "transition", "-f", "-")
		Expect(dig(host.json("", "record", "get", goal), "resource", "record", "outcome", "state")).To(Equal("pursuing"))
		found := host.json("", "reference", "list", "--uri", "skift:release#12")
		Expect(dig(found, "references", 0, "id")).To(Equal(ref))
		Expect(dig(host.json("", "search", "--query", "release"), "hits")).NotTo(BeNil())
	})
})
