package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

func writeEmptyConfig(dir string) string {
	GinkgoHelper()
	path := filepath.Join(dir, "config.json")
	Expect(os.WriteFile(path, []byte("{}"), 0o644)).To(Succeed())
	return path
}

var _ = Describe("Every procedure", func() {
	It("is reachable from the CLI at each command its surface option names", func() {
		service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")
		Expect(service.Methods().Len()).To(BeNumerically(">", 40))
		for i := range service.Methods().Len() {
			m := service.Methods().Get(i)
			surface := proto.GetExtension(m.Options(), horizonv1.E_Surface).(*horizonv1.MethodSurface)
			Expect(surface.GetCli()).NotTo(BeEmpty(), string(m.Name()))
			for _, c := range surface.GetCli() {
				status, stdout, stderr := run(append(strings.Fields(c.GetPath()), "--help")...)
				Expect(status).To(Equal(0), "%s: horizon %s --help: %s", m.Name(), c.GetPath(), stderr)
				Expect(stdout).To(ContainSubstring("--file"), "%s: horizon %s is not the derived command", m.Name(), c.GetPath())
			}
		}
	})
})

var _ = Describe("A derived command's --schema", func() {
	It("prints its request's JSON Schema, with the fields and masks a --file request needs, and calls nothing", func() {
		status, stdout, stderr := run("record", "update", "--schema", "--address", "http://127.0.0.1:1")
		Expect(status).To(Equal(0), stderr)
		var schema map[string]any
		Expect(json.Unmarshal([]byte(stdout), &schema)).To(Succeed())
		Expect(schema).To(HaveKeyWithValue("type", "object"))
		Expect(stdout).To(ContainSubstring(`"idempotency_key"`))
		Expect(stdout).To(ContainSubstring(`"update_mask"`))
		Expect(stdout).To(ContainSubstring("outcome.criteria"), "the mask's paths are described")
	})

	It("is the same schema for a kind's convenience as for the procedure it calls", func() {
		_, viaConvenience, _ := run("outcome", "create", "--schema")
		_, viaRecord, _ := run("record", "create", "--schema")
		Expect(viaConvenience).To(Equal(viaRecord))
	})
})

var _ = Describe("Every derived command", func() {
	It("prints a request schema with --schema", func() {
		service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")
		for i := range service.Methods().Len() {
			m := service.Methods().Get(i)
			surface := proto.GetExtension(m.Options(), horizonv1.E_Surface).(*horizonv1.MethodSurface)
			for _, c := range surface.GetCli() {
				status, stdout, _ := run(append(strings.Fields(c.GetPath()), "--help")...)
				if status != 0 || !strings.Contains(stdout, "The request is the procedure's") {
					continue // a hand-written command, such as export
				}
				status, stdout, stderr := run(append(strings.Fields(c.GetPath()), "--schema")...)
				Expect(status).To(Equal(0), "horizon %s --schema: %s", c.GetPath(), stderr)
				var schema map[string]any
				Expect(json.Unmarshal([]byte(stdout), &schema)).To(Succeed(), "horizon %s --schema", c.GetPath())
				Expect(schema).To(HaveKeyWithValue("type", "object"), c.GetPath())
			}
		}
	})
})
