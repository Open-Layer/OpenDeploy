package config

import (
	"log/slog"
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	cfg, err := Load([]string{"PATH=/usr/bin", "HOME=/root"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":9700" || cfg.DataDir != "/data" || cfg.TLS != TLSAuto {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.DockerHost != "unix:///var/run/docker.sock" || cfg.LogLevel != slog.LevelInfo || cfg.LogFormat != "json" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.Port() != "9700" || cfg.Loopback() {
		t.Errorf("port = %q, loopback = %v", cfg.Port(), cfg.Loopback())
	}
}

func TestValues(t *testing.T) {
	cfg, err := Load([]string{
		"OPENDEPLOY_LISTEN=127.0.0.1:8443",
		"OPENDEPLOY_DATA_DIR=/var/lib/opendeploy/",
		"OPENDEPLOY_TLS_CERT=/certs/panel.crt",
		"OPENDEPLOY_TLS_KEY=/certs/panel.key",
		"OPENDEPLOY_TLS_HOSTS= panel.example.test , 192.0.2.10 ,",
		"OPENDEPLOY_DOCKER_HOST=tcp://127.0.0.1:2375",
		"OPENDEPLOY_LOG_LEVEL=debug",
		"OPENDEPLOY_LOG_FORMAT=TEXT",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLS != TLSCustom {
		t.Errorf("a certificate without OPENDEPLOY_TLS must mean custom: %q", cfg.TLS)
	}
	if cfg.DataDir != "/var/lib/opendeploy" || cfg.Port() != "8443" || !cfg.Loopback() {
		t.Errorf("unexpected values: %+v", cfg)
	}
	if strings.Join(cfg.TLSHosts, "|") != "panel.example.test|192.0.2.10" {
		t.Errorf("hosts = %q", cfg.TLSHosts)
	}
	if cfg.LogLevel != slog.LevelDebug || cfg.LogFormat != "text" {
		t.Errorf("unexpected log settings: %+v", cfg)
	}
}

func TestEmptyValueKeepsTheDefault(t *testing.T) {
	cfg, err := Load([]string{"OPENDEPLOY_LISTEN=", "OPENDEPLOY_TLS=  "})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":9700" || cfg.TLS != TLSAuto {
		t.Errorf("unexpected values: %+v", cfg)
	}
}

func TestProblems(t *testing.T) {
	cases := map[string][]string{
		"is not a variable of OpenDeploy": {"OPENDEPLOY_TLSS=off"},
		"OPENDEPLOY_LISTEN must be":       {"OPENDEPLOY_LISTEN=9700"},
		"must be set together":            {"OPENDEPLOY_TLS_CERT=/a.crt"},
		"which needs":                     {"OPENDEPLOY_TLS=custom"},
		"which does not use":              {"OPENDEPLOY_TLS=off", "OPENDEPLOY_TLS_CERT=/a.crt", "OPENDEPLOY_TLS_KEY=/a.key"},
		"OPENDEPLOY_TLS must be":          {"OPENDEPLOY_TLS=sometimes"},
		"OPENDEPLOY_DOCKER_HOST must":     {"OPENDEPLOY_DOCKER_HOST=/var/run/docker.sock"},
		"OPENDEPLOY_LOG_LEVEL must be":    {"OPENDEPLOY_LOG_LEVEL=loud"},
		"OPENDEPLOY_LOG_FORMAT must be":   {"OPENDEPLOY_LOG_FORMAT=xml"},
	}
	for want, environ := range cases {
		_, err := Load(environ)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Load(%v) = %v, want an error with %q", environ, err, want)
		}
	}
}

func TestEveryProblemIsReported(t *testing.T) {
	_, err := Load([]string{"OPENDEPLOY_LISTEN=nope", "OPENDEPLOY_LOG_FORMAT=xml", "OPENDEPLOY_TYPO=1"})
	if err == nil {
		t.Fatal("no error")
	}
	if got := strings.Count(err.Error(), "\n  - "); got != 3 {
		t.Errorf("the error has %d problems, want 3: %v", got, err)
	}
}

func TestDescribeHasNoPaths(t *testing.T) {
	cfg, err := Load([]string{"OPENDEPLOY_TLS_CERT=/secret/panel.crt", "OPENDEPLOY_TLS_KEY=/secret/panel.key"})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range cfg.Describe() {
		if text, ok := value.(string); ok && strings.Contains(text, "/secret/") {
			t.Errorf("the description shows the path of the key: %q", text)
		}
	}
}
