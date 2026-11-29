package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// request is the request the derived command at path builds from args,
// without calling anything.
func request(stdin string, path string, args ...string) (proto.Message, string, error) {
	GinkgoHelper()
	root := newRoot(&app{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}})
	cmd, rest, err := root.Find(append(strings.Fields(path), args...))
	Expect(err).NotTo(HaveOccurred())
	Expect(cmd.ParseFlags(rest)).To(Succeed())
	cmd.SetIn(strings.NewReader(stdin))
	d := derivations[cmd]
	Expect(d).NotTo(BeNil(), "horizon %s is not a derived command", path)
	return buildRequest(cmd, d.method.Input(), d.command, cmd.Flags().Args(), d.flags)
}

var _ = Describe("A derived command's request", func() {
	It("fills positional arguments and the command's fixed values", func() {
		req, minted, err := request("", "record get", "01JDW4Z9X8Y7W6V5T4S3R2Q1P0")
		Expect(err).NotTo(HaveOccurred())
		Expect(minted).To(BeEmpty(), "a read carries no idempotency key")
		Expect(proto.Equal(req, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{
			Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: "01JDW4Z9X8Y7W6V5T4S3R2Q1P0"},
		}})).To(BeTrue(), "%v", req)
	})

	It("fills a mutation's plain fields from flags and mints an idempotency key", func() {
		req, minted, err := request("", "area create", "--name", "Writing", "--parent-id", "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", "--rationale", "a new home")
		Expect(err).NotTo(HaveOccurred())
		r := req.(*horizonv1.CreateAreaRequest)
		Expect(r.GetMutation().GetName()).To(Equal("Writing"))
		Expect(r.GetMutation().GetParentId()).To(Equal("01JDW4Z9X8Y7W6V5T4S3R2Q1P0"))
		Expect(r.GetRationale()).To(Equal("a new home"))
		Expect(r.GetIdempotencyKey()).To(Equal(minted))
		Expect(minted).To(HaveLen(26))
	})

	It("keeps an idempotency key the caller gives, so a retry is the same request", func() {
		req, minted, err := request("", "area create", "--name", "Writing", "--idempotency-key", "retry-me")
		Expect(err).NotTo(HaveOccurred())
		Expect(minted).To(BeEmpty())
		Expect(req.(*horizonv1.CreateAreaRequest).GetIdempotencyKey()).To(Equal("retry-me"))
	})

	It("maps the surface's flag aliases into nested fields, a Unit included", func() {
		req, _, err := request("", "context", "--area", "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", "--descendants")
		Expect(err).NotTo(HaveOccurred())
		area := req.(*horizonv1.GetContextRequest).GetScope().GetArea()
		Expect(area.GetAreaId()).To(Equal("01JDW4Z9X8Y7W6V5T4S3R2Q1P0"))
		Expect(area.GetIncludeDescendants()).To(BeTrue())

		req, _, err = request("", "record list", "--unassigned")
		Expect(err).NotTo(HaveOccurred())
		Expect(req.(*horizonv1.ListRecordsRequest).GetScope().GetUnassigned()).NotTo(BeNil())
	})

	It("reads the whole request from --file or stdin, with flags overriding it", func() {
		dir := GinkgoT().TempDir()
		path := filepath.Join(dir, "req.json")
		Expect(os.WriteFile(path, []byte(`{"mutation": {"name": "From file", "description": "kept"}}`), 0o644)).To(Succeed())
		req, _, err := request("", "area create", "--file", path, "--name", "From flag")
		Expect(err).NotTo(HaveOccurred())
		m := req.(*horizonv1.CreateAreaRequest).GetMutation()
		Expect(m.GetName()).To(Equal("From flag"))
		Expect(m.GetDescription()).To(Equal("kept"))

		req, _, err = request(`{"query": "preservation", "kinds": ["inquiry", "outcome"]}`, "search", "--file", "-")
		Expect(err).NotTo(HaveOccurred())
		Expect(req.(*horizonv1.SearchRequest).GetKinds()).To(Equal([]horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_INQUIRY, horizonv1.RecordKind_RECORD_KIND_OUTCOME}))
	})

	It("refuses a request file with an unknown field, rather than dropping it", func() {
		_, _, err := request(`{"mutation": {"nom": "Typo"}}`, "area create", "--file", "-")
		Expect(err).To(MatchError(ContainSubstring(`unknown field "nom"`)))
	})
})
