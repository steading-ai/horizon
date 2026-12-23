// Package config is horizon's configuration: every setting the CLI, the
// MCP server, and the service read, each bound explicitly to a flag, a
// HORIZON_* environment variable, a key in the JSON config file, and a
// default. The precedence is exactly that order: an explicit flag, then the
// environment, then the file, then the default
// (docs/adrs/007-following-the-wiki-where-skift-differs.md,
// docs/configuration.md).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// Key is one setting.
type Key struct {
	// Name is the setting's key in the config file.
	Name string
	// Flag is its long flag, without dashes.
	Flag string
	// Shorthand is its one-letter flag, if any.
	Shorthand string
	// Env is its environment variable.
	Env string
	// Usage is its flag's help.
	Usage string
	// value is the flag's type and default.
	value func(*pflag.FlagSet, Key)
}

// The settings.
var (
	Address = Key{Name: "address", Flag: "address", Env: "HORIZON_ADDRESS",
		Usage: "base URL of the service over the tailnet or a loopback listener; when empty the client uses the unix socket",
		value: stringFlag("")}
	Socket = Key{Name: "socket", Flag: "socket", Env: "HORIZON_SOCKET",
		Usage: "path of the service's unix socket (default $XDG_RUNTIME_DIR/horizon/horizon.sock, else /run/horizon/horizon.sock; a client takes the first of those that exists)",
		value: stringFlag("")}
	Output = Key{Name: "output", Flag: "output", Shorthand: "o", Env: "HORIZON_OUTPUT",
		Usage: "output format, json or text (default text on a terminal, json otherwise)",
		value: stringFlag("")}
	DatabaseURL = Key{Name: "database_url", Flag: "database-url", Env: "HORIZON_DATABASE_URL",
		Usage: "PostgreSQL connection URL of the instance's database",
		value: stringFlag("")}
	HTTPAddress = Key{Name: "http_address", Flag: "http-address", Env: "HORIZON_HTTP_ADDRESS",
		Usage: "loopback host:port for the web UI and the browser's API; empty serves no HTTP listener",
		value: stringFlag("")}
	HTTPTrusted = Key{Name: "http_trusted", Flag: "http-trusted", Env: "HORIZON_HTTP_TRUSTED",
		Usage: "act on loopback HTTP requests as the principal mapped to the server's own uid; any local process can then reach it",
		value: boolFlag(false)}
	CORSOrigins = Key{Name: "cors_origins", Flag: "cors-origin", Env: "HORIZON_CORS_ORIGINS",
		Usage: "browser origin allowed besides the served one, for a separately hosted UI; repeatable, or comma-separated in the environment",
		value: stringSliceFlag()}
	TailnetHostname = Key{Name: "tailnet_hostname", Flag: "tailnet-hostname", Env: "HORIZON_TAILNET_HOSTNAME",
		Usage: "join the tailnet as this node and serve there too; the auth key comes from TS_AUTHKEY",
		value: stringFlag("")}
	TailnetTags = Key{Name: "tailnet_tags", Flag: "tailnet-tag", Env: "HORIZON_TAILNET_TAGS",
		Usage: "ACL tag the tailnet node advertises, such as tag:service; repeatable, or comma-separated in the environment; an OAuth client secret in TS_AUTHKEY needs one",
		value: stringSliceFlag()}
	TailnetStateDir = Key{Name: "tailnet_state_dir", Flag: "tailnet-state-dir", Env: "HORIZON_TAILNET_STATE_DIR",
		Usage: "where the tailnet node keeps its state (default $XDG_STATE_HOME/horizon/tailnet)",
		value: stringFlag("")}
	TailnetWireGuardPort = Key{Name: "tailnet_wireguard_port", Flag: "tailnet-wireguard-port", Env: "HORIZON_TAILNET_WIREGUARD_PORT",
		Usage: "UDP port the tailnet node's WireGuard listens on; 0 picks one at every start, and a fixed one is what a router can forward",
		value: uint16Flag(0)}
	LogLevel = Key{Name: "log_level", Flag: "log-level", Env: "HORIZON_LOG_LEVEL",
		Usage: "least severe log level written: debug, info, warn, or error",
		value: stringFlag("info")}
	ShutdownTimeout = Key{Name: "shutdown_timeout", Flag: "shutdown-timeout", Env: "HORIZON_SHUTDOWN_TIMEOUT",
		Usage: "how long a stopping server waits for in-flight requests",
		value: durationFlag(30 * time.Second)}
)

// Keys is every setting.
var Keys = []Key{Address, Socket, Output, DatabaseURL, HTTPAddress, HTTPTrusted, CORSOrigins, TailnetHostname, TailnetTags, TailnetStateDir, TailnetWireGuardPort, LogLevel, ShutdownTimeout}

// The config file's own location is not a key in the file.
const (
	// ConfigFlag is the flag naming the config file.
	ConfigFlag = "config"
	// EnvConfig is the environment variable naming the config file.
	EnvConfig = "HORIZON_CONFIG"
)

func stringFlag(def string) func(*pflag.FlagSet, Key) {
	return func(f *pflag.FlagSet, k Key) { f.StringP(k.Flag, k.Shorthand, def, k.Usage) }
}

func boolFlag(def bool) func(*pflag.FlagSet, Key) {
	return func(f *pflag.FlagSet, k Key) { f.BoolP(k.Flag, k.Shorthand, def, k.Usage) }
}

func stringSliceFlag() func(*pflag.FlagSet, Key) {
	return func(f *pflag.FlagSet, k Key) { f.StringSliceP(k.Flag, k.Shorthand, nil, k.Usage) }
}

func uint16Flag(def uint16) func(*pflag.FlagSet, Key) {
	return func(f *pflag.FlagSet, k Key) { f.Uint16P(k.Flag, k.Shorthand, def, k.Usage) }
}

func durationFlag(def time.Duration) func(*pflag.FlagSet, Key) {
	return func(f *pflag.FlagSet, k Key) { f.DurationP(k.Flag, k.Shorthand, def, k.Usage) }
}

// AddFlags adds keys' flags to f. A command adds the flags of the keys it
// reads; every key is still read from the environment and the file.
func AddFlags(f *pflag.FlagSet, keys ...Key) {
	for _, k := range keys {
		if f.Lookup(k.Flag) == nil {
			k.value(f, k)
		}
	}
}

// AddConfigFlag adds --config to f.
func AddConfigFlag(f *pflag.FlagSet) {
	if f.Lookup(ConfigFlag) == nil {
		f.String(ConfigFlag, "", "path of the JSON config file (default $XDG_CONFIG_HOME/horizon/config.json)")
	}
}

// Settings is the effective value of every key.
type Settings struct {
	// File is the config file read, or empty when none was.
	File    string
	Address string
	// Socket is the unix socket named by a setting, or serve's default
	// when none names one, which SocketDefaulted then says.
	Socket          string
	SocketDefaulted bool
	Output          string
	DatabaseURL     string
	HTTPAddress     string
	HTTPTrusted     bool
	CORSOrigins     []string
	TailnetHostname string
	TailnetTags     []string
	TailnetStateDir string
	// TailnetWireGuardPort is the UDP port the node's WireGuard listens
	// on; zero leaves it to tsnet.
	TailnetWireGuardPort uint16
	LogLevel             string
	ShutdownTimeout      time.Duration
}

// Load resolves every key from the flags in f, the environment, the config
// file, and the defaults. An explicitly named config file that does not
// exist is an error; the default one may be absent.
func Load(f *pflag.FlagSet) (Settings, error) {
	v := viper.New()
	for _, k := range Keys {
		if flag := f.Lookup(k.Flag); flag != nil {
			if err := v.BindPFlag(k.Name, flag); err != nil {
				return Settings{}, err
			}
		}
		if err := v.BindEnv(k.Name, k.Env); err != nil {
			return Settings{}, err
		}
	}
	v.SetDefault(LogLevel.Name, "info")
	v.SetDefault(ShutdownTimeout.Name, 30*time.Second)
	v.SetDefault(HTTPTrusted.Name, false)

	file, explicit := configPath(f)
	s := Settings{}
	var err error
	if file != "" {
		v.SetConfigFile(file)
		v.SetConfigType("json")
		switch err := v.ReadInConfig(); {
		case err == nil:
			s.File = file
		case !explicit && errors.Is(err, fs.ErrNotExist):
		default:
			return Settings{}, fmt.Errorf("config: read %s: %w", file, err)
		}
	}

	s.Address = v.GetString(Address.Name)
	s.Socket = v.GetString(Socket.Name)
	s.Output = v.GetString(Output.Name)
	s.DatabaseURL = v.GetString(DatabaseURL.Name)
	s.HTTPAddress = v.GetString(HTTPAddress.Name)
	if s.HTTPTrusted, err = parseBool(v.Get(HTTPTrusted.Name), HTTPTrusted); err != nil {
		return Settings{}, err
	}
	s.CORSOrigins = splitList(v.GetStringSlice(CORSOrigins.Name))
	s.TailnetHostname = v.GetString(TailnetHostname.Name)
	s.TailnetTags = splitList(v.GetStringSlice(TailnetTags.Name))
	s.TailnetStateDir = v.GetString(TailnetStateDir.Name)
	if s.TailnetWireGuardPort, err = parsePort(v.Get(TailnetWireGuardPort.Name), TailnetWireGuardPort); err != nil {
		return Settings{}, err
	}
	s.LogLevel = strings.ToLower(v.GetString(LogLevel.Name))
	switch s.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Settings{}, fmt.Errorf("config: %s %q is not debug, info, warn, or error", LogLevel.Name, s.LogLevel)
	}
	if s.ShutdownTimeout, err = parseDuration(v.Get(ShutdownTimeout.Name), ShutdownTimeout); err != nil {
		return Settings{}, err
	}
	if s.ShutdownTimeout <= 0 {
		return Settings{}, fmt.Errorf("config: %s %s is not a positive duration", ShutdownTimeout.Name, s.ShutdownTimeout)
	}
	if s.Socket == "" {
		s.Socket = DefaultSocketPath()
		s.SocketDefaulted = true
	}
	if s.TailnetStateDir == "" {
		s.TailnetStateDir = filepath.Join(stateHome(), "horizon", "tailnet")
	}
	switch s.Output {
	case "", "json", "text":
	default:
		return Settings{}, fmt.Errorf("config: output %q is not json or text", s.Output)
	}
	return s, nil
}

// configPath is the config file to read and whether it was named
// explicitly, by --config or HORIZON_CONFIG.
func configPath(f *pflag.FlagSet) (string, bool) {
	if flag := f.Lookup(ConfigFlag); flag != nil && flag.Changed {
		return flag.Value.String(), true
	}
	if path := os.Getenv(EnvConfig); path != "" {
		return path, true
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "horizon", "config.json"), false
}

// parseBool reads a boolean setting, refusing a value that is not one rather
// than reading it as false.
func parseBool(raw any, k Key) (bool, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return false, fmt.Errorf("config: %s %q is not true or false", k.Name, v)
		}
		return b, nil
	}
	return false, fmt.Errorf("config: %s %v is not true or false", k.Name, raw)
}

// parseDuration reads a duration setting, which needs a unit: a bare number
// such as 30 is refused rather than read as nanoseconds.
func parseDuration(raw any, k Key) (time.Duration, error) {
	switch v := raw.(type) {
	case time.Duration:
		return v, nil
	case string:
		d, err := time.ParseDuration(v)
		if err != nil {
			return 0, fmt.Errorf("config: %s %q is not a duration with a unit, such as 30s", k.Name, v)
		}
		return d, nil
	}
	return 0, fmt.Errorf("config: %s %v is not a duration with a unit, such as 30s", k.Name, raw)
}

// parsePort reads a UDP port setting, 0 to 65535, refusing anything else
// rather than reading it as 0. A flag and the environment give a string, the
// config file a number.
func parsePort(raw any, k Key) (uint16, error) {
	switch v := raw.(type) {
	case nil:
		return 0, nil
	case string:
		port, err := strconv.ParseUint(strings.TrimSpace(v), 10, 16)
		if err != nil {
			return 0, fmt.Errorf("config: %s %q is not a port from 0 to 65535", k.Name, v)
		}
		return uint16(port), nil
	case float64:
		if v < 0 || v > 65535 || v != float64(uint16(v)) {
			return 0, fmt.Errorf("config: %s %v is not a port from 0 to 65535", k.Name, v)
		}
		return uint16(v), nil
	case int:
		if v < 0 || v > 65535 {
			return 0, fmt.Errorf("config: %s %v is not a port from 0 to 65535", k.Name, v)
		}
		return uint16(v), nil
	case uint16:
		return v, nil
	}
	return 0, fmt.Errorf("config: %s %v is not a port from 0 to 65535", k.Name, raw)
}

// splitList splits comma-separated entries, as an environment variable
// gives a list, and drops empty ones.
func splitList(in []string) []string {
	var out []string
	for _, item := range in {
		for part := range strings.SplitSeq(item, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// SystemSocketPath is where a system service's socket lives.
const SystemSocketPath = "/run/horizon/horizon.sock"

// DefaultSocketPath is the service's socket when nothing names one:
// horizon/horizon.sock under $XDG_RUNTIME_DIR when it is set, and the
// system service's socket otherwise.
func DefaultSocketPath() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "horizon", "horizon.sock")
	}
	return SystemSocketPath
}

// ClientSocketPath is the socket a client dials when nothing names one:
// the caller's own service's, under $XDG_RUNTIME_DIR, when it exists, and
// otherwise the system service's when that exists. With neither, it is
// [DefaultSocketPath], which an error then names.
func ClientSocketPath() string {
	return clientSocketPath(DefaultSocketPath(), SystemSocketPath)
}

func clientSocketPath(own, system string) string {
	if _, err := os.Stat(own); err == nil {
		return own
	}
	if _, err := os.Stat(system); err == nil {
		return system
	}
	return own
}

func stateHome() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	return filepath.Join(home, ".local", "state")
}
