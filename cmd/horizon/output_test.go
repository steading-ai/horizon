package main_test

import (
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
	"google.golang.org/protobuf/proto"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// responseOf is a new response message of the procedure a command calls.
func responseOf(path string) proto.Message {
	GinkgoHelper()
	for _, c := range horizonv1surface.HorizonServiceCommands {
		if c.Path == path {
			return c.NewResponse()
		}
	}
	Fail("no generated command " + path)
	return nil
}

var _ = Describe("The CLI's output and exit status", Label(testsupport.DBLabel), func() {
	It("prints each response as the codec's JSON on one line, and exits 0, 1, or 2 as documented", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		Expect(in.run("demo", "seed")).To(gexec.Exit(0))
		list := in.run("record", "list", "-o", "json", "--page-size", "1")
		Expect(list).To(gexec.Exit(0))
		id := jsonOut(list)["records"].([]any)[0].(map[string]any)["id"].(string)

		By("each command's -o json is one line that is exactly the codec's JSON of its response")
		for _, args := range [][]string{
			{"capabilities"},
			{"record", "list", "--page-size", "3"},
			{"record", "get", id},
			{"area", "list"},
			{"search", "--query", "recovery"},
			{"roadmap", "show"},
			{"portfolio", "show"},
			{"history", "--type", "record", "--id", id},
			{"changes", "list", "--page-size", "2"},
			{"changes", "head"},
			{"context", "--global"},
			{"outcome", "create", "--title", "Made by the spec", "--desired-condition", "It holds", "--tag", "spec"},
		} {
			s := in.run(append(args, "-o", "json")...)
			Expect(s).To(gexec.Exit(0), strings.Join(args, " "))
			out := string(s.Out.Contents())
			Expect(strings.Count(out, "\n")).To(Equal(1), "%s prints one line", strings.Join(args, " "))
			path := strings.Join(args[:len(args)-countFlagsAndArgs(args)], " ")
			res := responseOf(path)
			Expect(codec.Unmarshal([]byte(out), res)).To(Succeed(), path)
			again, err := codec.Marshal(res)
			Expect(err).NotTo(HaveOccurred())
			Expect(strings.TrimSuffix(out, "\n")).To(Equal(string(again)), path)
		}

		By("a kind convenience builds the same record as record create --file")
		made := in.run("outcome", "create", "--title", "Twin", "--desired-condition", "Twins match", "-o", "json")
		fromFile := in.runIn(`{"mutation":{"record":{"title":"Twin","outcome":{"state":"proposed","desired_condition":"Twins match"}}}}`, "record", "create", "--file", "-", "-o", "json")
		Expect(made).To(gexec.Exit(0))
		Expect(fromFile).To(gexec.Exit(0))
		one := dig(jsonOut(made), "result", "resources", 0, "resource", "record").(map[string]any)
		two := dig(jsonOut(fromFile), "result", "resources", 0, "resource", "record").(map[string]any)
		for _, k := range []string{"id", "meta"} {
			delete(one, k)
			delete(two, k)
		}
		Expect(one).To(Equal(two))

		By("text output puts titles beside IDs, with states, revisions, and dates in their zone")
		in.env = append(in.env, "TZ=UTC")
		got := jsonOut(in.run("record", "get", id, "-o", "json"))
		record := dig(got, "resource", "record").(map[string]any)
		text := string(in.run("record", "list", "-o", "text").Out.Contents())
		Expect(text).To(MatchRegexp(`(?m)^  \S+ +` + regexpQuote(record["title"].(string)) + ` +` + id + ` +\S.* +rev \d+ +\d{4}-\d\d-\d\d \d\d:\d\d:\d\d UTC$`))
		detail := string(in.run("record", "get", id, "-o", "text").Out.Contents())
		Expect(detail).To(HavePrefix("resource: "))
		Expect(detail).To(ContainSubstring(record["title"].(string) + "  " + id))
		Expect(detail).To(MatchRegexp(`created_at: \d{4}-\d\d-\d\d \d\d:\d\d:\d\d UTC`))

		By("an API error exits 1 with one JSON error on stderr and nothing on stdout")
		missing := in.run("record", "get", "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", "-o", "json")
		Expect(missing).To(gexec.Exit(1))
		Expect(missing.Out.Contents()).To(BeEmpty())
		Expect(strings.Count(string(missing.Err.Contents()), "\n")).To(Equal(1))
		e := errorOf(missing)
		Expect(e.Code).To(Equal("not_found"))
		Expect(e.Details).NotTo(BeEmpty())

		By("a usage error exits 2, with the JSON error and no usage text")
		usage := in.run("record", "list", "--no-such-flag")
		Expect(usage).To(gexec.Exit(2))
		Expect(errorOf(usage).Code).To(Equal("invalid_argument"))
		Expect(string(usage.Err.Contents())).NotTo(ContainSubstring("Usage:"))
	})
})

func regexpQuote(s string) string { return regexp.QuoteMeta(s) }

// countFlagsAndArgs is how many trailing words of a command line are not
// the command's path: everything from its first flag or ID on.
func countFlagsAndArgs(args []string) int {
	for i, a := range args {
		if strings.HasPrefix(a, "-") || len(a) == 26 {
			return len(args) - i
		}
	}
	return 0
}
