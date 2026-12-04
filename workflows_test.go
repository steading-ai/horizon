package horizon_test

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.yaml.in/yaml/v3"
)

// workflowsDir holds the workflows, each a .yml file.
const workflowsDir = ".github/workflows/"

// ciDocument is the page that says what each workflow does.
const ciDocument = "docs/ci.md"

// workflow is the part of a GitHub Actions workflow the specs reason
// about: what starts it, what each job may do, and what each step runs.
type workflow struct {
	On          map[string]workflowTrigger `yaml:"on"`
	Permissions yaml.Node                  `yaml:"permissions"`
	Env         map[string]string          `yaml:"env"`
	Jobs        map[string]workflowJob     `yaml:"jobs"`

	// source is the file as written, for what the fields above leave out.
	source string
}

type workflowTrigger struct {
	Branches []string       `yaml:"branches"`
	Tags     []string       `yaml:"tags"`
	Inputs   map[string]any `yaml:"inputs"`
	Outputs  map[string]any `yaml:"outputs"`
}

type workflowJob struct {
	RunsOn         any               `yaml:"runs-on"`
	Needs          stringOrList      `yaml:"needs"`
	Uses           string            `yaml:"uses"`
	Environment    string            `yaml:"environment"`
	Permissions    map[string]string `yaml:"permissions"`
	Outputs        map[string]string `yaml:"outputs"`
	TimeoutMinutes int               `yaml:"timeout-minutes"`
	Container      struct {
		Image string `yaml:"image"`
	} `yaml:"container"`
	Strategy struct {
		Matrix struct {
			Include []map[string]string `yaml:"include"`
		} `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []workflowStep `yaml:"steps"`
}

type workflowStep struct {
	Name string            `yaml:"name"`
	If   string            `yaml:"if"`
	ID   string            `yaml:"id"`
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	With map[string]any    `yaml:"with"`
	Env  map[string]string `yaml:"env"`
}

// stringOrList reads a field GitHub lets be one name or a list of them.
type stringOrList []string

func (s *stringOrList) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*s = []string{node.Value}
		return nil
	}
	var list []string
	if err := node.Decode(&list); err != nil {
		return err
	}
	*s = list
	return nil
}

// workflowFiles names every workflow under .github/workflows, by file name.
func workflowFiles() []string {
	GinkgoHelper()
	var names []string
	for _, name := range trackedFiles() {
		if isWorkflow(name) {
			names = append(names, strings.TrimPrefix(name, workflowsDir))
		}
	}
	return names
}

// isWorkflow reports whether a path from the repository root names a
// workflow file.
func isWorkflow(name string) bool {
	return strings.HasPrefix(name, workflowsDir) && strings.HasSuffix(name, ".yml") && !strings.Contains(strings.TrimPrefix(name, workflowsDir), "/")
}

// loadWorkflow parses a workflow under .github/workflows.
func loadWorkflow(name string) workflow {
	GinkgoHelper()
	raw, err := os.ReadFile(filepath.Join(workflowsDir, name))
	Expect(err).NotTo(HaveOccurred())
	var w workflow
	Expect(yaml.Unmarshal(raw, &w)).To(Succeed(), name)
	w.source = string(raw)
	return w
}

// defaultPermissions is what the workflow grants every job that states
// none of its own, when it is written as a mapping: empty for
// `permissions: {}`, and nil when it is absent or a scalar.
func (w workflow) defaultPermissions() map[string]string {
	GinkgoHelper()
	if w.Permissions.Kind != yaml.MappingNode {
		return nil
	}
	granted := map[string]string{}
	Expect(w.Permissions.Decode(&granted)).To(Succeed())
	return granted
}

// triggers names the events that start a workflow.
func (w workflow) triggers() []string {
	names := make([]string, 0, len(w.On))
	for name := range w.On {
		names = append(names, name)
	}
	return names
}

// secretsContext matches each use of the secrets context, capturing the
// secret's name where the use names one.
var secretsContext = regexp.MustCompile(`\bsecrets\b(?:\.(\w+))?`)

// secrets names the secret read at each place the workflow uses the
// secrets context, anywhere in the file. A use that names no single
// secret, such as passing every secret on, is an empty name.
func (w workflow) secrets() []string {
	var names []string
	for _, use := range secretsContext.FindAllStringSubmatch(w.source, -1) {
		names = append(names, use[1])
	}
	return names
}

// scripts returns every step's run script, in no particular order.
func (w workflow) scripts() []string {
	var scripts []string
	for _, job := range w.Jobs {
		for _, step := range job.Steps {
			if step.Run != "" {
				scripts = append(scripts, step.Run)
			}
		}
	}
	return scripts
}

// steps returns every step of every job using the named action, at any
// version, in no particular order across jobs.
func (w workflow) steps(action string) []workflowStep {
	var steps []workflowStep
	for _, job := range w.Jobs {
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, action+"@") {
				steps = append(steps, step)
			}
		}
	}
	return steps
}

// actions names every action the workflow's steps use, with its version.
func (w workflow) actions() []string {
	var used []string
	for _, job := range w.Jobs {
		for _, step := range job.Steps {
			if step.Uses != "" && !strings.HasPrefix(step.Uses, "./") && !slices.Contains(used, step.Uses) {
				used = append(used, step.Uses)
			}
		}
	}
	return used
}

// commands splits a run script into its commands, one per line once
// backslash continuations are joined.
func commands(script string) []string {
	return strings.Split(strings.ReplaceAll(script, "\\\n", " "), "\n")
}

// actionsLock is the part of .github/workflows/actions.lock the specs read:
// the actions each workflow uses, and the commit each one is pinned to.
type actionsLock struct {
	Workflows    map[string][]string `yaml:"workflows"`
	Dependencies map[string]struct {
		Commit string `yaml:"commit"`
	} `yaml:"dependencies"`
}

var _ = Describe("Every workflow", func() {
	It("declares its permissions, bounds each job's time, and persists no credentials", func() {
		names := workflowFiles()
		Expect(names).To(ContainElements("check.yml", "actions-lock.yml"))
		for _, name := range names {
			w := loadWorkflow(name)
			By("given " + name)
			Expect(w.Permissions.Kind).NotTo(BeZero(), "%s declares its default permissions, so a job holds only what it asks for", name)
			if w.Permissions.Kind == yaml.ScalarNode {
				Expect(w.Permissions.Value).To(Equal("read-all"), "%s's default permissions grant no more than read", name)
			}
			if w.Permissions.Kind == yaml.MappingNode {
				var granted map[string]string
				Expect(w.Permissions.Decode(&granted)).To(Succeed())
				for scope, level := range granted {
					Expect(level).To(Equal("read"), "%s grants %s: %s to every job; a job that needs to write asks for it itself", name, scope, level)
				}
			}
			for job, definition := range w.Jobs {
				if definition.Uses != "" {
					continue
				}
				Expect(definition.TimeoutMinutes).To(BeNumerically(">", 0), "%s's job %s sets timeout-minutes", name, job)
			}
			for _, step := range w.steps("actions/checkout") {
				Expect(step.With).To(HaveKeyWithValue("persist-credentials", false), "%s checks out without leaving its token in .git/config", name)
			}
			for _, step := range w.steps("useblacksmith/checkout") {
				Expect(step.With).To(HaveKeyWithValue("persist-credentials", false), "%s checks out without leaving its token in .git/config", name)
			}
		}
	})

	It("uses only actions actions.lock pins, at the versions it pins", func() {
		raw, err := os.ReadFile(filepath.Join(workflowsDir, "actions.lock"))
		Expect(err).NotTo(HaveOccurred())
		var lock actionsLock
		Expect(yaml.Unmarshal(raw, &lock)).To(Succeed())
		for _, name := range workflowFiles() {
			used := loadWorkflow(name).actions()
			slices.Sort(used)
			pinned := slices.Clone(lock.Workflows[workflowsDir+name])
			slices.Sort(pinned)
			Expect(used).To(Equal(pinned), "actions.lock lists the actions %s uses; run gh actions-lock", name)
			for _, action := range used {
				Expect(lock.Dependencies).To(HaveKey(action), "actions.lock pins %s", action)
				Expect(lock.Dependencies[action].Commit).To(MatchRegexp(`^sha1-[0-9a-f]{40}$`), "%s is pinned to a commit", action)
			}
		}
	})
})

var _ = Describe("The check workflow", func() {
	It("lints and runs every spec, the browser's included, on each pull request and push to main", func() {
		w := loadWorkflow("check.yml")
		Expect(w.On).To(HaveKey("pull_request"))
		Expect(w.On).To(HaveKey("push"))
		Expect(w.On["push"].Branches).To(Equal([]string{"main"}))

		var run []string
		for _, script := range w.scripts() {
			run = append(run, commands(script)...)
		}
		Expect(run).To(ContainElements("make lint", "make test", "make test-web"))

		By("and the database specs reach the runner's Docker through testcontainers")
		Expect(w.Env).To(HaveKeyWithValue("DOCKER_HOST", "unix:///var/run/docker.sock"))

		By("with the full history, which the version and buf breaking read")
		for job, definition := range w.Jobs {
			for _, step := range definition.Steps {
				if strings.HasPrefix(step.Uses, "useblacksmith/checkout@") {
					Expect(step.With).To(HaveKeyWithValue("fetch-depth", 0), "job %s", job)
				}
			}
		}
	})
})

var _ = Describe("The CI document", func() {
	It("links every workflow, and no workflow that does not exist", func() {
		By("given the workflow files")
		var workflows []string
		for _, name := range workflowFiles() {
			workflows = append(workflows, workflowsDir+name)
		}

		By("when docs/ci.md is read")
		raw, err := os.ReadFile(ciDocument)
		Expect(err).NotTo(HaveOccurred())
		links, _ := scanMarkdown(string(raw))
		var linked []string
		for _, link := range links {
			if hasScheme.MatchString(link.dest) {
				continue
			}
			target, _, _ := strings.Cut(link.dest, "#")
			file := path.Join(path.Dir(ciDocument), target)
			if isWorkflow(file) && !slices.Contains(linked, file) {
				linked = append(linked, file)
			}
		}

		By("then each workflow is linked from it")
		for _, name := range workflows {
			Expect(linked).To(ContainElement(name), "%s has no entry in %s", name, ciDocument)
		}

		By("and every workflow it links exists")
		for _, name := range linked {
			Expect(workflows).To(ContainElement(name), fmt.Sprintf("%s links %s, which is not a workflow", ciDocument, name))
		}
	})
})
