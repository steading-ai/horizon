package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"

	"github.com/steading-ai/horizon/internal/config"
)

// isolate clears every HORIZON_* variable and points the default config
// file and runtime directory into a fresh directory, so a spec sees only
// what it sets.
func isolate() string {
	GinkgoHelper()
	dir := GinkgoT().TempDir()
	for _, k := range config.Keys {
		GinkgoT().Setenv(k.Env, "")
		Expect(os.Unsetenv(k.Env)).To(Succeed())
	}
	GinkgoT().Setenv(config.EnvConfig, "")
	Expect(os.Unsetenv(config.EnvConfig)).To(Succeed())
	GinkgoT().Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	GinkgoT().Setenv("XDG_RUNTIME_DIR", filepath.Join(dir, "run"))
	GinkgoT().Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	return dir
}

// flags is a flag set carrying every key's flag and --config.
func flags() *pflag.FlagSet {
	f := pflag.NewFlagSet("spec", pflag.ContinueOnError)
	config.AddConfigFlag(f)
	config.AddFlags(f, config.Keys...)
	return f
}

// writeConfig writes the default config file with the given keys.
func writeConfig(dir string, values map[string]any) {
	GinkgoHelper()
	path := filepath.Join(dir, "config", "horizon", "config.json")
	Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
	raw, err := json.Marshal(values)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(path, raw, 0o644)).To(Succeed())
}

// keyCase is one key's four layers: what the default gives, and a value to
// set in the file, the environment, and the flag, each with what the
// settings then read.
type keyCase struct {
	key        config.Key
	def        any
	file, env  any
	envText    string
	flagArg    string
	flagResult any
	read       func(config.Settings) any
}

var _ = Describe("Configuration precedence", func() {
	DescribeTable("is flag, then HORIZON_* environment, then the config file, then the default, for every key",
		func(c keyCase) {
			dir := isolate()

			By("given nothing, the key takes its default")
			s, err := config.Load(flags())
			Expect(err).NotTo(HaveOccurred())
			def := c.def
			if fn, ok := def.(func(string) any); ok {
				def = fn(dir)
			}
			Expect(c.read(s)).To(Equal(def))

			By("given the config file, it beats the default")
			writeConfig(dir, map[string]any{c.key.Name: c.file})
			s, err = config.Load(flags())
			Expect(err).NotTo(HaveOccurred())
			Expect(s.File).NotTo(BeEmpty())
			Expect(c.read(s)).To(Equal(fileResult(c)))

			By("given the environment too, it beats the file")
			GinkgoT().Setenv(c.key.Env, c.envText)
			s, err = config.Load(flags())
			Expect(err).NotTo(HaveOccurred())
			Expect(c.read(s)).To(Equal(c.env))

			By("given the flag too, it beats the environment")
			f := flags()
			Expect(f.Parse([]string{"--" + c.key.Flag + "=" + c.flagArg})).To(Succeed())
			s, err = config.Load(f)
			Expect(err).NotTo(HaveOccurred())
			Expect(c.read(s)).To(Equal(c.flagResult))
		},
		Entry("address", keyCase{key: config.Address, def: "", file: "http://file.example", env: "http://env.example", envText: "http://env.example", flagArg: "http://flag.example", flagResult: "http://flag.example",
			read: func(s config.Settings) any { return s.Address }}),
		Entry("socket", keyCase{key: config.Socket, def: func(dir string) any { return filepath.Join(dir, "run", "horizon", "horizon.sock") },
			file: "/file.sock", env: "/env.sock", envText: "/env.sock", flagArg: "/flag.sock", flagResult: "/flag.sock",
			read: func(s config.Settings) any { return s.Socket }}),
		Entry("output", keyCase{key: config.Output, def: "", file: "text", env: "json", envText: "json", flagArg: "text", flagResult: "text",
			read: func(s config.Settings) any { return s.Output }}),
		Entry("database_url", keyCase{key: config.DatabaseURL, def: "", file: "postgres://file", env: "postgres://env", envText: "postgres://env", flagArg: "postgres://flag", flagResult: "postgres://flag",
			read: func(s config.Settings) any { return s.DatabaseURL }}),
		Entry("http_address", keyCase{key: config.HTTPAddress, def: "", file: "127.0.0.1:1", env: "127.0.0.1:2", envText: "127.0.0.1:2", flagArg: "127.0.0.1:3", flagResult: "127.0.0.1:3",
			read: func(s config.Settings) any { return s.HTTPAddress }}),
		Entry("http_trusted", keyCase{key: config.HTTPTrusted, def: false, file: true, env: false, envText: "false", flagArg: "true", flagResult: true,
			read: func(s config.Settings) any { return s.HTTPTrusted }}),
		Entry("cors_origins", keyCase{key: config.CORSOrigins, def: []string(nil), file: []string{"https://file.example"},
			env: []string{"https://a.example", "https://b.example"}, envText: "https://a.example,https://b.example",
			flagArg: "https://flag.example", flagResult: []string{"https://flag.example"},
			read: func(s config.Settings) any { return s.CORSOrigins }}),
		Entry("tailnet_hostname", keyCase{key: config.TailnetHostname, def: "", file: "file-node", env: "env-node", envText: "env-node", flagArg: "flag-node", flagResult: "flag-node",
			read: func(s config.Settings) any { return s.TailnetHostname }}),
		Entry("tailnet_tags", keyCase{key: config.TailnetTags, def: []string(nil), file: []string{"tag:file"},
			env: []string{"tag:service", "tag:env"}, envText: "tag:service,tag:env",
			flagArg: "tag:flag", flagResult: []string{"tag:flag"},
			read: func(s config.Settings) any { return s.TailnetTags }}),
		Entry("tailnet_state_dir", keyCase{key: config.TailnetStateDir, def: func(dir string) any { return filepath.Join(dir, "state", "horizon", "tailnet") },
			file: "/file/state", env: "/env/state", envText: "/env/state", flagArg: "/flag/state", flagResult: "/flag/state",
			read: func(s config.Settings) any { return s.TailnetStateDir }}),
		Entry("tailnet_wireguard_port", keyCase{key: config.TailnetWireGuardPort, def: uint16(0), file: 41670, env: uint16(41671), envText: "41671", flagArg: "41672", flagResult: uint16(41672),
			read: func(s config.Settings) any { return s.TailnetWireGuardPort }}),
		Entry("log_level", keyCase{key: config.LogLevel, def: "info", file: "warn", env: "error", envText: "error", flagArg: "debug", flagResult: "debug",
			read: func(s config.Settings) any { return s.LogLevel }}),
		Entry("shutdown_timeout", keyCase{key: config.ShutdownTimeout, def: 30 * time.Second, file: "10s", env: 20 * time.Second, envText: "20s", flagArg: "5s", flagResult: 5 * time.Second,
			read: func(s config.Settings) any { return s.ShutdownTimeout }}),
	)

	It("covers every key", func() {
		Expect(config.Keys).To(HaveLen(13), "a key added to config.Keys needs an entry in the precedence table above")
	})

	It("reads the config file --config names over HORIZON_CONFIG, over the default location", func() {
		dir := isolate()
		named := func(name, address string) string {
			path := filepath.Join(dir, name+".json")
			Expect(os.WriteFile(path, []byte(`{"address": "`+address+`"}`), 0o644)).To(Succeed())
			return path
		}
		writeConfig(dir, map[string]any{"address": "http://default.example"})
		s, err := config.Load(flags())
		Expect(err).NotTo(HaveOccurred())
		Expect(s.Address).To(Equal("http://default.example"))

		GinkgoT().Setenv(config.EnvConfig, named("env", "http://env-file.example"))
		s, err = config.Load(flags())
		Expect(err).NotTo(HaveOccurred())
		Expect(s.Address).To(Equal("http://env-file.example"))

		f := flags()
		Expect(f.Parse([]string{"--config", named("flag", "http://flag-file.example")})).To(Succeed())
		s, err = config.Load(f)
		Expect(err).NotTo(HaveOccurred())
		Expect(s.Address).To(Equal("http://flag-file.example"))
	})

	It("fails on a named config file that does not exist, and tolerates a missing default one", func() {
		dir := isolate()
		_, err := config.Load(flags())
		Expect(err).NotTo(HaveOccurred())

		f := flags()
		Expect(f.Parse([]string{"--config", filepath.Join(dir, "missing.json")})).To(Succeed())
		_, err = config.Load(f)
		Expect(err).To(MatchError(ContainSubstring("missing.json")))
	})

	DescribeTable("refuses a value it cannot read, rather than reading it as zero or false",
		func(env, value, want string) {
			isolate()
			GinkgoT().Setenv(env, value)
			_, err := config.Load(flags())
			Expect(err).To(MatchError(ContainSubstring(want)))
		},
		Entry("a duration without a unit", config.ShutdownTimeout.Env, "30", "not a duration with a unit"),
		Entry("a duration that is not one", config.ShutdownTimeout.Env, "abc", "not a duration with a unit"),
		Entry("a boolean that is not one", config.HTTPTrusted.Env, "yes", "not true or false"),
		Entry("a log level that is not one", config.LogLevel.Env, "loud", "not debug, info, warn, or error"),
		Entry("a shutdown timeout that is not positive", config.ShutdownTimeout.Env, "-5s", "not a positive duration"),
		Entry("a WireGuard port that is not a port", config.TailnetWireGuardPort.Env, "70000", "not a port from 0 to 65535"),
	)

	It("refuses a number for a duration in the config file", func() {
		dir := isolate()
		writeConfig(dir, map[string]any{"shutdown_timeout": 30})
		_, err := config.Load(flags())
		Expect(err).To(MatchError(ContainSubstring("not a duration with a unit")))
	})

	It("lets a client fall back to the system service's socket only when nothing names one and the caller runs none of its own", func() {
		dir := isolate()
		own := filepath.Join(dir, "run", "horizon", "horizon.sock")
		system := filepath.Join(dir, "system", "horizon.sock")

		By("given neither socket exists, it is the caller's own, which an error then names")
		Expect(config.ClientSocketPathFor(own, system)).To(Equal(own))

		By("given only the system service's exists, it is that")
		Expect(os.MkdirAll(filepath.Dir(system), 0o755)).To(Succeed())
		Expect(os.WriteFile(system, nil, 0o600)).To(Succeed())
		Expect(config.ClientSocketPathFor(own, system)).To(Equal(system))

		By("given the caller's own exists too, it is the caller's own")
		Expect(os.MkdirAll(filepath.Dir(own), 0o755)).To(Succeed())
		Expect(os.WriteFile(own, nil, 0o600)).To(Succeed())
		Expect(config.ClientSocketPathFor(own, system)).To(Equal(own))

		By("a socket named by a setting is never replaced, while serve's default says it is one")
		s, err := config.Load(flags())
		Expect(err).NotTo(HaveOccurred())
		Expect(s.Socket).To(Equal(own))
		Expect(s.SocketDefaulted).To(BeTrue())
		GinkgoT().Setenv(config.Socket.Env, "/named.sock")
		s, err = config.Load(flags())
		Expect(err).NotTo(HaveOccurred())
		Expect(s.Socket).To(Equal("/named.sock"))
		Expect(s.SocketDefaulted).To(BeFalse())
	})

	It("refuses an output format it does not know", func() {
		isolate()
		GinkgoT().Setenv(config.Output.Env, "yaml")
		_, err := config.Load(flags())
		Expect(err).To(MatchError(ContainSubstring(`"yaml" is not json or text`)))
	})
})

// fileResult is what the settings read after the file sets c's key, which
// for a duration is the parsed value.
func fileResult(c keyCase) any {
	if n, ok := c.file.(int); ok && c.key.Name == config.TailnetWireGuardPort.Name {
		return uint16(n)
	}
	if s, ok := c.file.(string); ok && c.key.Name == config.ShutdownTimeout.Name {
		d, err := time.ParseDuration(s)
		Expect(err).NotTo(HaveOccurred())
		return d
	}
	return c.file
}
