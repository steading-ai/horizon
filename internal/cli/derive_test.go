package cli_test

import (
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
