package compose

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

func load(t *testing.T, file, variables string) Stack {
	t.Helper()
	stack, err := Load(context.Background(), Source{Name: "shop", File: file, Variables: variables})
	if err != nil {
		t.Fatalf("the file is not valid: %v", err)
	}
	return stack
}

func refuse(t *testing.T, file, variables string) *Error {
	t.Helper()
	stack, err := Load(context.Background(), Source{Name: "shop", File: file, Variables: variables})
	var invalid *Error
	if !errors.As(err, &invalid) {
		t.Fatalf("it accepted the file, or failed in another way: %v\n%+v", err, stack)
	}
	return invalid
}

func fields(e *Error) []string {
	var out []string
	for _, problem := range e.Problems {
		out = append(out, problem.Field+" "+problem.Code)
	}
	return out
}

func env(service docker.StackService) map[string]string {
	out := map[string]string{}
	for _, v := range service.Container.Env {
		out[v.Name] = v.Value
	}
	return out
}

func TestLoadReadsAStack(t *testing.T) {
	stack := load(t, `
version: "3.9"
x-note: anything
services:
  web:
    image: nginx:${TAG}
    x-other: anything
    ports: ["127.0.0.1:8080:80", "443", "53:53/udp"]
    expose: [9000, 9001-9002/udp]
    environment:
      - MODE=production
      - FROM_STACK
      - NOWHERE
    depends_on:
      db:
        condition: service_healthy
    networks:
      front: {aliases: [www]}
      back: {priority: 10, ipv4_address: 172.28.0.5}
    volumes:
      - data:/usr/share/nginx/html:ro
      - /srv/site:/srv
      - type: tmpfs
        target: /cache
        tmpfs: {size: 16m, mode: 0755}
    deploy:
      resources:
        limits: {cpus: "0.1", memory: 64M, pids: 50}
        reservations: {memory: 32M}
    restart: on-failure:3
    stop_grace_period: 1m30s
    extra_hosts: ["host.docker.internal:host-gateway"]
  db:
    image: postgres:17
    command: postgres -c "shared_buffers=64MB"
    tmpfs: /tmp:size=1m,mode=1777
    healthcheck:
      test: pg_isready
      interval: 5s
      retries: 4
    ulimits: {nofile: 1024, nproc: {soft: 10, hard: 20}}
    configs:
      - source: tuning
        target: /etc/tuning.conf
        mode: 0400
        uid: "70"
    secrets: [password]
networks:
  front:
  back:
    internal: true
    ipam: {config: [{subnet: 172.28.0.0/16}]}
volumes:
  data:
  shared: {external: true, name: everybody}
configs:
  tuning: {content: "level=${LEVEL:-1}"}
secrets:
  password: {environment: DB_PASSWORD}
`, "TAG=1.29\nFROM_STACK='from the stack'\nDB_PASSWORD=word\n")

	spec := stack.Spec
	if spec.Name != "shop" || len(spec.Services) != 2 || spec.Services[0].Name != "db" || spec.Services[1].Name != "web" {
		t.Fatalf("services: %+v", spec.Services)
	}
	db, web := spec.Services[0], spec.Services[1]

	if web.Container.Image != "nginx:1.29" {
		t.Errorf("image %q", web.Container.Image)
	}
	if got := env(web); len(got) != 2 || got["MODE"] != "production" || got["FROM_STACK"] != "from the stack" {
		t.Errorf("environment %v", got)
	}
	ports := []docker.PublishedPort{
		{HostIP: "127.0.0.1", HostPort: 8080, ContainerPort: 80, Protocol: "tcp"},
		{ContainerPort: 443, Protocol: "tcp"},
		{HostPort: 53, ContainerPort: 53, Protocol: "udp"},
	}
	if !slices.Equal(web.Container.Ports, ports) {
		t.Errorf("ports %+v", web.Container.Ports)
	}
	if !slices.Equal(web.Expose, []string{"9000/tcp", "9001/udp", "9002/udp"}) {
		t.Errorf("expose %v", web.Expose)
	}
	if len(web.DependsOn) != 1 || web.DependsOn[0] != (docker.StackDependency{Service: "db", Condition: docker.WaitHealthy}) {
		t.Errorf("dependencies %+v", web.DependsOn)
	}
	// The one with more priority goes first.
	if len(web.Networks) != 2 || web.Networks[0].Network != "shop_back" || web.Networks[0].IPv4 != "172.28.0.5" ||
		!slices.Equal(web.Networks[1].Aliases, []string{"web", "www"}) {
		t.Errorf("networks %+v", web.Networks)
	}
	mounts := []docker.StackMount{
		{MountSpec: docker.MountSpec{Type: "volume", Source: "shop_data", Target: "/usr/share/nginx/html", ReadOnly: true}},
		{MountSpec: docker.MountSpec{Type: "bind", Source: "/srv/site", Target: "/srv"}, CreatePath: true},
		{MountSpec: docker.MountSpec{Type: "tmpfs", Target: "/cache"}, Size: 16 << 20, Mode: 0o755},
	}
	if !slices.Equal(web.Mounts, mounts) {
		t.Errorf("mounts %+v", web.Mounts)
	}
	if web.Container.CPUs != 0.1 || web.Container.MemoryBytes != 64<<20 || web.Processes != 50 || web.MemoryReserveBytes != 32<<20 {
		t.Errorf("limits %+v", web)
	}
	if web.Container.RestartPolicy != docker.RestartOnFailure || web.Container.MaxRetries != 3 || web.StopTimeout == nil || *web.StopTimeout != 90 {
		t.Errorf("restart %q %d, stop %v", web.Container.RestartPolicy, web.Container.MaxRetries, web.StopTimeout)
	}
	if !slices.Equal(web.ExtraHosts, []string{"host.docker.internal:host-gateway"}) {
		t.Errorf("hosts %v", web.ExtraHosts)
	}

	if !slices.Equal(db.Container.Command, []string{"postgres", "-c", "shared_buffers=64MB"}) {
		t.Errorf("command %q", db.Container.Command)
	}
	if len(db.Mounts) != 1 || db.Mounts[0].Size != 1<<20 || db.Mounts[0].Mode != 0o1777 {
		t.Errorf("tmpfs %+v", db.Mounts)
	}
	if db.Health == nil || !slices.Equal(db.Health.Test, []string{"CMD-SHELL", "pg_isready"}) || db.Health.Interval != 5*time.Second || db.Health.Retries != 4 {
		t.Errorf("health %+v", db.Health)
	}
	if !slices.Equal(db.Ulimits, []docker.Ulimit{{Name: "nofile", Soft: 1024, Hard: 1024}, {Name: "nproc", Soft: 10, Hard: 20}}) {
		t.Errorf("ulimits %+v", db.Ulimits)
	}
	files := []docker.StackFile{
		{Path: "/etc/tuning.conf", Content: "level=1", UID: 70, Mode: 0o400},
		{Path: "/run/secrets/password", Content: "word", Mode: 0o444},
	}
	if !slices.Equal(db.Files, files) {
		t.Errorf("files %+v", db.Files)
	}
	if len(db.Networks) != 1 || db.Networks[0].Network != "shop_default" {
		t.Errorf("the default network is missing: %+v", db.Networks)
	}

	if len(spec.Networks) != 3 || spec.Networks[0].Name != "shop_back" || !spec.Networks[0].Internal ||
		len(spec.Networks[0].Subnets) != 1 || spec.Networks[1].Name != "shop_default" {
		t.Errorf("networks %+v", spec.Networks)
	}
	if len(spec.Volumes) != 2 || spec.Volumes[0].Name != "shop_data" || spec.Volumes[1].Name != "everybody" || !spec.Volumes[1].External {
		t.Errorf("volumes %+v", spec.Volumes)
	}
	if len(stack.Unset) != 0 {
		t.Errorf("unset %v", stack.Unset)
	}
}

func TestVariablesOfTheStack(t *testing.T) {
	file := `
services:
  web:
    image: ${IMAGE}:${TAG:-latest}
    env_file: ./.env
    environment: {TOKEN: own, LITERAL: "$${IMAGE}", EMPTY: "${MISSING}"}
`
	stack := load(t, file, "# a comment\nIMAGE=nginx\nTOKEN=shared\nURL=http://${IMAGE}/\nCOMPOSE_PROFILES=x\n")
	got := env(stack.Spec.Services[0])
	want := map[string]string{"IMAGE": "nginx", "TOKEN": "own", "URL": "http://nginx/", "LITERAL": "${IMAGE}", "EMPTY": ""}
	if len(got) != len(want) {
		t.Errorf("environment %v", got)
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s is %q, and not %q", name, got[name], value)
		}
	}
	if stack.Spec.Services[0].Container.Image != "nginx:latest" {
		t.Errorf("image %q", stack.Spec.Services[0].Container.Image)
	}
	if !slices.Equal(stack.Unset, []string{"MISSING"}) {
		t.Errorf("unset %v", stack.Unset)
	}

	if e := refuse(t, "services: {web: {image: '${IMAGE:?say which}'}}", ""); !strings.Contains(e.Detail, "say which") {
		t.Errorf("a variable that has to exist: %v", e)
	}
	if e := refuse(t, file, "IMAGE='nginx"); !e.InVariables || e.Detail == "" {
		t.Errorf("variables that nobody can read: %+v", e)
	}
}

// The page that installs a template writes the answers in this way. The values
// are the ones of web/src/catalog/install.test.ts.
func TestVariablesAsTheInterfaceWritesThem(t *testing.T) {
	for line, want := range map[string]string{
		`plain-1.2/x:y`:      "plain-1.2/x:y",
		`two words`:          "two words",
		`it's`:               "it's",
		`a\b`:                `a\b`,
		`a#b`:                "a#b",
		`'a$b$$c${D}'`:       "a$b$$c${D}",
		`' a #b '`:           " a #b ",
		`'"quoted"'`:         `"quoted"`,
		`"'a' \"b\" $$c \\"`: `'a' "b" $c \`,
		`"a\\$$b"`:           `a\$b`,
		`"one\n'two'"`:       "one\n'two'",
		"'\u0085a\u0085'":    "\u0085a\u0085",
	} {
		values, err := variables("BEFORE=1\nX=" + line + "\nAFTER=2\n")
		if err != nil || values["X"] != want || values["BEFORE"] != "1" || values["AFTER"] != "2" {
			t.Errorf("X=%s has %q, want %q (%v)", line, values["X"], want, err)
		}
	}
}

func TestProfiles(t *testing.T) {
	file := `
services:
  web: {image: a, depends_on: {tools: {condition: service_started, required: false}}}
  tools: {image: b, profiles: [debug]}
`
	stack := load(t, file, "")
	if len(stack.Spec.Services) != 1 || len(stack.Spec.Services[0].DependsOn) != 0 || !slices.Equal(stack.Disabled, []string{"tools"}) {
		t.Errorf("without the profile: %+v, disabled %v", stack.Spec.Services, stack.Disabled)
	}
	stack = load(t, file, "COMPOSE_PROFILES=other, debug")
	if len(stack.Spec.Services) != 2 || len(stack.Disabled) != 0 {
		t.Errorf("with the profile: %+v, disabled %v", stack.Spec.Services, stack.Disabled)
	}
}

// Nothing in a file can make the panel read another one, and it cannot see
// the environment of the panel. The canary is in a file that exists, with the
// permissions of the test.
func TestNothingLeavesTheText(t *testing.T) {
	const canary = "canary-of-the-panel"
	folder := t.TempDir()
	write := func(name, text string) string {
		at := filepath.Join(folder, name)
		if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return at
	}
	environment := write("own.env", "CANARY="+canary+"\n")
	other := write("other.yaml", "services: {web: {image: "+canary+"}}\n")
	t.Setenv("OD_CANARY", canary)
	t.Chdir(folder)

	for name, c := range map[string]struct{ file, field string }{
		"include":           {"include: [" + other + "]\nservices: {web: {image: a}}", "include unsupported"},
		"include, relative": {"include: [other.yaml]\nservices: {web: {image: a}}", "include unsupported"},
		"extends":           {"services: {web: {image: a, extends: {file: " + other + ", service: web}}}", "services.web.extends unsupported"},
		"env_file":          {"services: {web: {image: a, env_file: " + environment + "}}", "services.web.env_file[0] unsupported_value"},
		"env_file, relative": {"services: {web: {image: a, env_file: [{path: own.env, required: false}]}}",
			"services.web.env_file[0] unsupported_value"},
		"label_file":     {"services: {web: {image: a, label_file: " + environment + "}}", "services.web.label_file unsupported"},
		"config":         {"services: {web: {image: a}}\nconfigs: {c: {file: " + environment + "}}", "configs.c.file unsupported"},
		"secret":         {"services: {web: {image: a}}\nsecrets: {s: {file: " + environment + "}}", "secrets.s.file unsupported"},
		"build":          {"services: {web: {build: .}}", "services.web.build needs_repository"},
		"credentials":    {"services: {web: {image: a, credential_spec: {file: own.env}}}", "services.web.credential_spec unsupported"},
		"relative mount": {"services: {web: {image: a, volumes: ['./data:/data']}}", "services.web.volumes[0] relative_path"},
		"home":           {"services: {web: {image: a, volumes: ['~/data:/data']}}", "services.web.volumes[0] relative_path"},
	} {
		if e := refuse(t, c.file, ""); !slices.Contains(fields(e), c.field) {
			t.Errorf("%s: %v %s", name, fields(e), e.Detail)
		} else if strings.Contains(e.Error(), canary) {
			t.Errorf("%s: the error has the content of the file: %v", name, e)
		}
	}

	// Without a text, the parser would look for the file by its name.
	write(fileName, "services: {web: {image: "+canary+"}}\n")
	write(variablesFile, "CANARY="+canary+"\n")
	if e := refuse(t, "", ""); strings.Contains(e.Error(), canary) {
		t.Errorf("it read %s: %v", fileName, e)
	}

	stack := load(t, `services: {web: {image: a, environment: ["OD_CANARY", "OTHER=${OD_CANARY}"], command: "echo $$OD_CANARY `+"`cat "+environment+"` $$(cat "+environment+`)"}}`,
		"INNER=${OD_CANARY}\n")
	service := stack.Spec.Services[0]
	if got := env(service); len(got) != 1 || got["OTHER"] != "" {
		t.Errorf("the environment of the panel: %v", got)
	}
	// What looks as a command is text. The container receives it.
	if command := strings.Join(service.Container.Command, " "); strings.Contains(command, canary) || !strings.Contains(command, "`cat "+environment+"`") {
		t.Errorf("command %q", command)
	}
	if !slices.Contains(stack.Unset, "OD_CANARY") {
		t.Errorf("unset %v", stack.Unset)
	}
}

func TestLoadSaysWhatItDoesNotSupport(t *testing.T) {
	for file, want := range map[string]string{
		"services: {web: {image: a, runtime: runc}}":                                                        "services.web.runtime unsupported",
		"services: {web: {image: a, platform: linux/arm64}}":                                                "services.web.platform unsupported",
		"services: {web: {image: a, develop: {watch: []}}}":                                                 "",
		"services: {web: {image: a, links: [db]}, db: {image: b}}":                                          "services.web.links unsupported",
		"services: {web: {provider: {type: x}}}":                                                            "services.web.provider unsupported",
		"services: {web: {image: a, use_api_socket: true}}":                                                 "services.web.use_api_socket unsupported",
		"services: {web: {image: a, gpus: all}}":                                                            "services.web.gpus unsupported",
		"services: {web: {image: a, post_start: [{command: x}]}}":                                           "services.web.post_start unsupported",
		"services: {x-web: {image: a, runtime: runc}}":                                                      "services.x-web.runtime unsupported",
		"services: {web: {image: a}}\nmodels: {m: {model: x}}":                                              "models unsupported",
		"services: {web: {image: a, logging: {options: {max-size: 1m, syslog-address: 'udp://10.0.0.9'}}}}": "services.web.logging.options.syslog-address unsupported_value",
		"services: {web: {image: a, logging: {driver: syslog}}}":                                            "services.web.logging.driver unsupported_value",
		"services: {web: {image: a, deploy: {mode: global}}}":                                               "services.web.deploy.mode unsupported_value",
		"services: {web: {image: a, deploy: {placement: {constraints: [x]}}}}":                              "services.web.deploy.placement unsupported",
		"services: {web: {image: a, ports: ['8000-8002:80']}}":                                              "services.web.ports[0] unsupported_value",
		"services: {web: {image: a, scale: 2, ports: ['80:80']}}":                                           "services.web.ports[0] invalid",
		"services: {web: {image: a, labels: {com.docker.compose.project: other}}}":                          "services.web.labels unsupported_value",
		"services: {web: {image: a}}\nvolumes: {v: {labels: [com.docker.compose.project=other]}}":           "volumes.v.labels unsupported_value",
		"services: {web: {image: a, tmpfs: /run, secrets: [s]}}\nsecrets: {s: {environment: X}}":            "services.web.secrets[0] invalid",
		"services: {web: {image: a, restart: sometimes}}":                                                   "services.web.restart unsupported_value",
		"services: {web: {image: a, pull_policy: daily}}":                                                   "services.web.pull_policy unsupported_value",
		"services: {web: {image: a, volumes: [{type: npipe, source: /a, target: /b}]}}":                     "services.web.volumes[0].type unsupported_value",
		"services: {web: {image: a, volumes: ['/a:/b'], tmpfs: /b}}":                                        "",
		"services: {web: {image: a, expose: ['1-65535']}}":                                                  "services.web.expose[0] too_many",
		"services: {web: {image: a, expose: ['80/x']}}":                                                     "services.web.expose[0] invalid",
		"services: {web: {image: a, scale: 300}}":                                                           "services too_many",
		"services: {web: {image: a, sysctls: {kernel.core_pattern: x, net.core.somaxconn: 9}}}":             "services.web.sysctls.kernel.core_pattern unsupported_value",
		"services: {web: {image: a, sysctls: ['vm/drop_caches=3']}}":                                        "services.web.sysctls.vm/drop_caches unsupported_value",
		"services: {web: {image: a, dns: nowhere}}":                                                         "services.web.dns invalid",
		"services: {web: {environment: {A: b}}}":                                                            "",
		"services: {web: {image: a, networks: {default: {ipv4_address: x}}}}":                               "services.web.networks.default.ipv4_address invalid",
		"services: {web: {image: a}}\nnetworks: {default: {ipam: {driver: dhcp}}}":                          "networks.default.ipam.driver unsupported",
		"services: {web: {image: a}}\nnetworks: {n: {ipam: {config: [{subnet: nope}]}}}":                    "networks.n.ipam.config[0].subnet invalid",
	} {
		e := refuse(t, file, "")
		if want == "" {
			// The parser says these ones.
			if e.Detail == "" && len(e.Problems) == 0 {
				t.Errorf("%s: no reason", file)
			}
			continue
		}
		if !slices.Contains(fields(e), want) {
			t.Errorf("%s: %v %s", file, fields(e), e.Detail)
		}
		for _, problem := range e.Problems {
			if problem.Detail == "" {
				t.Errorf("%s: %s has no text", file, problem.Field)
			}
		}
	}
}

func TestLoadFailsWithTheTextOfTheParser(t *testing.T) {
	for file, want := range map[string]string{
		"":                                    "empty",
		"services: [":                         "line",
		"services: {}":                        "",
		"- a":                                 "mapping",
		"services: {web: {imagen: a}}":        "imagen",
		"services: {web: {image: a, tty: 7}}": "",
	} {
		e := refuse(t, file, "")
		if !strings.Contains(e.Error(), want) || strings.Contains(e.Error(), "/nonexistent") {
			t.Errorf("%q: %v", file, e)
		}
	}
}

// The mistakes that people make most name the field, whatever the version of
// the parser says.
func TestLoadExplainsTheCommonMistakes(t *testing.T) {
	for file, want := range map[string]Problem{
		"services: {web: {imagen: a}}":                                                {Field: "services.web.imagen", Code: CodeUnknown},
		"servicios: {web: {image: a}}":                                                {Field: "servicios", Code: CodeUnknown},
		"services: {web: {image: a, ports: 80}}":                                      {Field: "services.web.ports", Code: CodeInvalid},
		"services: {web: {image: a, volumes: [{type: tmpfs, target: /a, sorce: b}]}}": {Field: "services.web.volumes[0].sorce", Code: CodeUnknown},
		"services: {web: {ports: ['80']}}":                                            {Field: "services.web.image", Code: CodeRequired},
		"services: {web: {image: a, depends_on: [db]}}":                               {Field: "services.web.depends_on", Code: CodeUndefined, Detail: "db"},
		"services: {web: {image: a, networks: [front]}}":                              {Field: "services.web.networks", Code: CodeUndefined, Detail: "front"},
		"services: {web: {image: a, volumes: ['data:/data']}}":                        {Field: "services.web.volumes", Code: CodeUndefined, Detail: "data"},
		"services: {web: {image: a, secrets: [password]}}":                            {Field: "services.web.secrets", Code: CodeUndefined, Detail: "password"},
		"services: {web: {image: a, configs: [page]}}":                                {Field: "services.web.configs", Code: CodeUndefined, Detail: "page"},
	} {
		e := refuse(t, file, "")
		if len(e.Problems) != 1 || e.Problems[0].Field != want.Field || e.Problems[0].Code != want.Code || e.Problems[0].Detail == "" ||
			(want.Detail != "" && e.Problems[0].Detail != want.Detail) {
			t.Errorf("%s: %+v, want %+v", file, e, want)
		}
	}
}

// A small text can describe a huge document.
func TestLoadRefusesABomb(t *testing.T) {
	bomb := "a: &a [x, x, x, x, x, x, x, x, x]\n"
	for i, name := 0, 'a'; i < 9; i, name = i+1, name+1 {
		next := string(name + 1)
		reference := "*" + string(name)
		bomb += next + ": &" + next + " [" + strings.Repeat(reference+", ", 8) + reference + "]\n"
	}
	start := time.Now()
	refuse(t, bomb+"services: {web: {image: a}}\n", "")
	if spent := time.Since(start); spent > 5*time.Second {
		t.Errorf("it needed %s", spent)
	}
}

func FuzzLoad(f *testing.F) {
	f.Add("services: {web: {image: a, ports: ['80:80']}}", "A=b")
	f.Add("services:\n  web:\n    image: ${A}\n    volumes: [data:/data]\nvolumes:\n  data:\n", "A=${B}\nB='c'")
	f.Add(`x-common: &common {restart: on-failure:3, labels: {a: b}}
services:
  web:
    <<: *common
    image: ${A:-nginx}:${B-latest}
    env_file: .env
    expose: [90-92/udp]
    networks: {front: {aliases: [www], ipv4_address: 172.28.0.5}}
    volumes: [/srv:/srv:ro, {type: tmpfs, target: /t, tmpfs: {size: 1m}}]
    healthcheck: {test: [CMD, "true"], interval: 5s, retries: 2}
    depends_on: {db: {condition: service_healthy}}
    deploy: {replicas: 2, resources: {limits: {cpus: "0.5", memory: 1g}}}
    ulimits: {nofile: {soft: 1, hard: 2}}
    configs: [{source: c, target: /c, mode: 0400, uid: "1"}]
  db: {image: b, profiles: [x], logging: {driver: local, options: {max-size: 1m}}, devices: [/dev/a:/dev/b:r]}
networks: {front: {ipam: {config: [{subnet: 172.28.0.0/16}]}}}
configs: {c: {content: "a=${A}"}}
---
services: {web: {ports: !override ["127.0.0.1:80-82:80-82"]}}
`, "A=1\nCOMPOSE_PROFILES=x\nexport C=\"${A}\\n\"\n")
	f.Add("services: {web: {image: a, tmpfs: '/run:size=1m'}}\nnetworks: {default: {ipam: {config: [{}]}}}", "")
	f.Fuzz(func(t *testing.T, file, variables string) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// It ends, and says either what the file has or why it cannot be used.
		start := time.Now()
		_, err := Load(ctx, Source{Name: "shop", File: file, Variables: variables})
		if spent := time.Since(start); spent > 5*time.Second {
			t.Errorf("it needed %s", spent)
		}
		var invalid *Error
		switch {
		case err == nil:
		case !errors.As(err, &invalid):
			t.Errorf("another error: %v", err)
		case invalid.Detail == crashed:
			t.Error("the reader crashed")
		}
	})
}
