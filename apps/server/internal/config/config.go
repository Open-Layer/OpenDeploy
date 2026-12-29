// Package config reads the configuration of the panel from environment
// variables that start with OPENDEPLOY_. Each one has a safe default.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strings"
)

// The ways to serve the panel.
const (
	// TLSAuto serves HTTPS with a certificate that the panel creates.
	TLSAuto = "auto"
	// TLSCustom serves HTTPS with a certificate of the operator.
	TLSCustom = "custom"
	// TLSOff serves plain HTTP, for a proxy on the same host that terminates
	// TLS. The session cookie is still marked as secure, so a browser only
	// sends it over HTTPS or to localhost.
	TLSOff = "off"
)

// Config is the configuration of the panel.
type Config struct {
	// Listen is the address of the server.
	Listen string
	// DataDir holds the database, the certificate and the keys.
	DataDir string
	// TLS is TLSAuto, TLSCustom or TLSOff.
	TLS string
	// TLSCert and TLSKey are the files of the certificate of the operator.
	TLSCert string
	TLSKey  string
	// TLSHosts are more names or addresses for the certificate that the
	// panel creates, besides localhost and the name of the host.
	TLSHosts []string
	// DockerHost is the address of Docker Engine.
	DockerHost string
	// LogLevel is the lowest level that the log shows.
	LogLevel slog.Level
	// LogFormat is "json" or "text".
	LogFormat string
}

// variable describes one environment variable, for the errors and the
// documentation.
type variable struct {
	name    string
	initial string
}

var variables = []variable{
	{"OPENDEPLOY_LISTEN", ":9700"},
	{"OPENDEPLOY_DATA_DIR", "/data"},
	{"OPENDEPLOY_TLS", ""},
	{"OPENDEPLOY_TLS_CERT", ""},
	{"OPENDEPLOY_TLS_KEY", ""},
	{"OPENDEPLOY_TLS_HOSTS", ""},
	{"OPENDEPLOY_DOCKER_HOST", "unix:///var/run/docker.sock"},
	{"OPENDEPLOY_LOG_LEVEL", "info"},
	{"OPENDEPLOY_LOG_FORMAT", "json"},
}

// Load reads the configuration from an environment, as os.Environ returns
// it. It reports every problem at once, and it refuses variables that it
// does not know, so a typing mistake does not go unnoticed.
func Load(environ []string) (Config, error) {
	values := map[string]string{}
	for _, v := range variables {
		values[v.name] = v.initial
	}
	var problems []string
	for _, entry := range environ {
		name, value, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(name, "OPENDEPLOY_") {
			continue
		}
		if !slices.ContainsFunc(variables, func(v variable) bool { return v.name == name }) {
			problems = append(problems, name+" is not a variable of OpenDeploy")
			continue
		}
		if value = strings.TrimSpace(value); value != "" {
			values[name] = value
		}
	}

	cfg := Config{
		Listen:     values["OPENDEPLOY_LISTEN"],
		DataDir:    values["OPENDEPLOY_DATA_DIR"],
		TLS:        strings.ToLower(values["OPENDEPLOY_TLS"]),
		TLSCert:    values["OPENDEPLOY_TLS_CERT"],
		TLSKey:     values["OPENDEPLOY_TLS_KEY"],
		DockerHost: values["OPENDEPLOY_DOCKER_HOST"],
		LogFormat:  strings.ToLower(values["OPENDEPLOY_LOG_FORMAT"]),
	}

	if _, _, err := net.SplitHostPort(cfg.Listen); err != nil {
		problems = append(problems, "OPENDEPLOY_LISTEN must be an address such as \":9700\" or \"127.0.0.1:9700\"")
	}

	if !filepath.IsAbs(cfg.DataDir) {
		absolute, err := filepath.Abs(cfg.DataDir)
		if err != nil {
			problems = append(problems, "OPENDEPLOY_DATA_DIR is not a usable path: "+err.Error())
		}
		cfg.DataDir = absolute
	}
	cfg.DataDir = filepath.Clean(cfg.DataDir)

	hasCert, hasKey := cfg.TLSCert != "", cfg.TLSKey != ""
	if hasCert != hasKey {
		problems = append(problems, "OPENDEPLOY_TLS_CERT and OPENDEPLOY_TLS_KEY must be set together")
	}
	switch cfg.TLS {
	case "":
		cfg.TLS = TLSAuto
		if hasCert && hasKey {
			cfg.TLS = TLSCustom
		}
	case TLSAuto:
		if hasCert || hasKey {
			problems = append(problems, "OPENDEPLOY_TLS is \"auto\", which does not use OPENDEPLOY_TLS_CERT and OPENDEPLOY_TLS_KEY")
		}
	case TLSCustom:
		if !hasCert || !hasKey {
			problems = append(problems, "OPENDEPLOY_TLS is \"custom\", which needs OPENDEPLOY_TLS_CERT and OPENDEPLOY_TLS_KEY")
		}
	case TLSOff:
		if hasCert || hasKey {
			problems = append(problems, "OPENDEPLOY_TLS is \"off\", which does not use OPENDEPLOY_TLS_CERT and OPENDEPLOY_TLS_KEY")
		}
	default:
		problems = append(problems, "OPENDEPLOY_TLS must be \"auto\", \"custom\" or \"off\"")
	}

	for host := range strings.SplitSeq(values["OPENDEPLOY_TLS_HOSTS"], ",") {
		if host = strings.TrimSpace(host); host != "" {
			cfg.TLSHosts = append(cfg.TLSHosts, host)
		}
	}

	if !strings.HasPrefix(cfg.DockerHost, "unix://") && !strings.HasPrefix(cfg.DockerHost, "tcp://") {
		problems = append(problems, "OPENDEPLOY_DOCKER_HOST must start with unix:// or tcp://")
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(values["OPENDEPLOY_LOG_LEVEL"])); err != nil {
		problems = append(problems, "OPENDEPLOY_LOG_LEVEL must be \"debug\", \"info\", \"warn\" or \"error\"")
	}
	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		problems = append(problems, "OPENDEPLOY_LOG_FORMAT must be \"json\" or \"text\"")
	}

	if len(problems) > 0 {
		return Config{}, errors.New("the configuration is not valid:\n  - " + strings.Join(problems, "\n  - "))
	}
	return cfg, nil
}

// Port is the port of the server.
func (c Config) Port() string {
	_, port, _ := net.SplitHostPort(c.Listen)
	return port
}

// Loopback says whether the server only listens on the local address.
func (c Config) Loopback() bool {
	host, _, _ := net.SplitHostPort(c.Listen)
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Describe returns the configuration for the log. It has no secrets.
func (c Config) Describe() []any {
	return []any{
		"listen", c.Listen,
		"data_dir", c.DataDir,
		"tls", c.TLS,
		"docker_host", c.DockerHost,
		"log_level", c.LogLevel.String(),
	}
}

// Variables lists the names and the defaults of the environment variables.
func Variables() []string {
	lines := make([]string, len(variables))
	for i, v := range variables {
		lines[i] = fmt.Sprintf("%s=%s", v.name, v.initial)
	}
	return lines
}
