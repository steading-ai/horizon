package main_test

import (
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// runIn runs horizon with stdin and waits for it.
func (in instance) runIn(stdin string, args ...string) *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(binary, args...)
	cmd.Env = in.env
	cmd.Stdin = strings.NewReader(stdin)
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	return session.Wait(time.Minute)
}

// jsonOut decodes a command's JSON output.
func jsonOut(s *gexec.Session) map[string]any {
	GinkgoHelper()
	Expect(s).To(gexec.Exit(0), string(s.Err.Contents()))
	var out map[string]any
	Expect(json.Unmarshal(s.Out.Contents(), &out)).To(Succeed(), string(s.Out.Contents()))
	return out
}

// dig walks a decoded JSON value by keys and indexes.
func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			v = v.(map[string]any)[k]
		case int:
			v = v.([]any)[k]
		}
	}
	return v
}

var _ = Describe("The area, changes, history, and get commands", Label(testsupport.DBLabel), func() {
	It("author areas, apply a ChangeSet from stdin, and read the result back", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))

		By("creating an area with flags")
		created := jsonOut(in.run("area", "create", "--name", "Steading", "-o", "json"))
		area := dig(created, "result", "resources", 0, "resource", "area").(map[string]any)
		id := area["id"].(string)
		uri := dig(area, "meta", "uri").(string)

		By("applying a ChangeSet read from stdin, with an alias")
		changeset := `{"idempotency_key": "cs-1", "rationale": "organize", "mutations": [
		  {"create_area": {"alias": "platform", "name": "Platform", "parent_id": "` + id + `"}},
		  {"create_area": {"name": "Runtime", "parent_id": "platform"}}
		]}`
		applied := jsonOut(in.runIn(changeset, "changes", "apply", "--file", "-", "-o", "json"))
		Expect(dig(applied, "result", "changed")).To(BeTrue())
		Expect(dig(applied, "result", "aliases", 0, "alias")).To(Equal("platform"))

		By("replaying it exactly, which changes nothing new")
		again := jsonOut(in.runIn(changeset, "changes", "apply", "--file", "-", "-o", "json"))
		Expect(again).To(Equal(applied))

		By("listing the tree in order")
		listed := jsonOut(in.run("area", "list", "-o", "json"))
		var names []string
		for _, e := range listed["areas"].([]any) {
			names = append(names, dig(e, "area", "name").(string))
		}
		Expect(names).To(Equal([]string{"Steading", "Platform", "Runtime"}))

		By("renaming, then reading the history and the resource by URI")
		Expect(in.runIn(`{"idempotency_key": "rn", "mutation": {"area_id": "`+id+`", "expected_revision": 1, "patch": {"name": "Steading suite"}, "update_mask": ["name"]}}`,
			"area", "update", "--file", "-")).To(gexec.Exit(0))
		history := jsonOut(in.run("history", "--type", "area", "--id", id, "-o", "json"))
		Expect(history["entries"]).To(HaveLen(2))
		Expect(dig(history, "entries", 0, "changed_fields")).To(ConsistOf("name"))
		got := jsonOut(in.run("get", uri, "-o", "json"))
		Expect(dig(got, "resource", "area", "name")).To(Equal("Steading suite"))
		got = jsonOut(in.run("area", "get", id, "-o", "json"))
		Expect(dig(got, "resource", "area", "meta", "revision")).To(Equal("2"))

		By("following the change log")
		changes := jsonOut(in.run("changes", "list", "-o", "json"))
		Expect(changes["changesets"]).To(HaveLen(3))
		Expect(dig(changes, "changesets", 1, "rationale")).To(Equal("organize"))
		Expect(dig(changes, "changesets", 1, "client", "kind")).To(Equal("cli"))

		By("and a stale update exits 1 with the conflict on stderr")
		s := in.runIn(`{"idempotency_key": "stale", "mutation": {"area_id": "`+id+`", "expected_revision": 1, "patch": {"name": "x"}, "update_mask": ["name"]}}`, "area", "update", "--file", "-")
		Expect(s).To(gexec.Exit(1))
		e := errorOf(s)
		Expect(e.Code).To(Equal("aborted"))
		Expect(string(e.Details[0])).To(ContainSubstring(`"reason":"revision_conflict"`))
		Expect(string(e.Details[0])).To(ContainSubstring(`"current_revision":"2"`))
	})
})
