package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// aPlan has a bit of everything that Railpack writes.
const aPlan = `{
	"caches": {"npm": {"directory": "/root/.npm", "type": "shared"}, "apt": {"directory": "var/cache/apt", "type": "locked"}},
	"exclude": ["node_modules"],
	"steps": [
		{"name": "build", "inputs": [{"step": "install"}, {"local": true, "include": ["."]}],
			"commands": [{"cmd": "sh -c 'npm run build && echo \"$HOME\" <<x'"}, {"cmd": "cp a\\ b \"c d\""}]},
		{"name": "packages:mise", "inputs": [{"image": "builder:1"}], "variables": {"MISE_DATA_DIR": "/mise"}, "assets": {"mise.toml": "[tools]\n"},
			"commands": [{"path": "/mise/shims"}, {"path": "/etc/mise/config.toml", "name": "mise.toml", "customName": "the versions"}, {"cmd": "mise install"}]},
		{"name": "install", "inputs": [{"step": "packages:mise"}], "caches": ["npm"], "variables": {"CI": "true", "SAYS": "it's $5 \\ \"now\""}, "assets": {"start": "#!/bin/sh\n"},
			"commands": [
				{"path": "/app/bin"}, {"path": "/mise/shims"},
				{"src": "package.json", "dest": "package.json"}, {"src": "package-lock.json*", "dest": "package-lock.json*"},
				{"src": "Gemfile*", "dest": "."}, {"src": "lib*", "dest": "."}, {"src": "config/one.exs", "dest": "config/"}, {"src": "nothing*", "dest": "."},
				{"image": "composer:latest", "src": "/usr/bin/composer", "dest": "/usr/bin/composer"},
				{"path": "start.sh", "name": "start", "mode": 493}]},
		{"name": "packages:apt", "inputs": [{"image": "runtime:1"}], "caches": ["apt"], "commands": [{"cmd": "apt-get install -y curl"}]}
	],
	"deploy": {
		"base": {"step": "packages:apt"},
		"inputs": [
			{"step": "install", "include": ["/app/node_modules", "logs/$x"]},
			{"step": "build", "include": ["."], "exclude": ["node_modules", "/app/"]},
			{"step": "build", "include": ["public"], "exclude": ["**/*.map"]},
			{"step": "packages:mise", "exclude": ["everything"]}
		],
		"startCommand": "node server.js --name 'a b'",
		"variables": {"NODE_ENV": "production"},
		"paths": ["/app/also"]
	}
}`

// aPlanWritten is what the panel does with it.
const aPlanWritten = `FROM runtime:1 AS step-packages-apt
WORKDIR /app
RUN --mount=type=cache,id=apt,target=/var/cache/apt,sharing=locked ["apt-get","install","-y","curl"]
FROM builder:1 AS step-packages-mise
WORKDIR /app
ENV MISE_DATA_DIR=/mise
ARG TOKEN
ENV PATH=/mise/shims:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
COPY ["assets/0","/etc/mise/config.toml"]
RUN ["mise","install"]
FROM step-packages-mise AS step-install
WORKDIR /app
ENV CI=true
ENV SAYS='it'"'"'s $5 \ "now"'
ARG TOKEN
ENV PATH=/app/bin:/mise/shims:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
COPY ["code/package.json","/app/package.json"]
COPY ["code/package-lock.json","/app/package-lock.json"]
COPY ["code/Gemfile","/app/Gemfile"]
COPY ["code/Gemfile.lock","/app/Gemfile.lock"]
COPY ["code/lib","/app/lib/"]
COPY ["code/lib[[]1].rb","/app/lib[1].rb"]
COPY ["code/config/one.exs","/app/config/one.exs"]
COPY --from=composer:latest ["/usr/bin/composer","/usr/bin/composer"]
COPY ["assets/1","/app/start.sh"]
FROM step-install AS step-build
WORKDIR /app
COPY ["code/","/app/"]
ARG TOKEN
RUN ["sh","-c","npm run build && echo \"$HOME\" \u003c\u003cx"]
RUN ["cp","a b","c d"]
FROM step-build AS part-1
RUN ["rm","-rf","--","/app/node_modules","/app/app"]
FROM step-build AS part-2
RUN ["/bin/bash","-O","globstar","-O","dotglob","-O","nullglob","-c","rm -rf -- /app/public/**/*.map"]
FROM step-packages-apt
WORKDIR /app
COPY --from=step-install ["/app/node_modules","/app/node_modules"]
COPY --from=step-install ["/app/logs/\\$x","/app/logs/\\$x"]
COPY --from=part-1 ["/app","/app"]
COPY --from=part-2 ["/app/public","/app/public"]
ENV CI=true
ENV MISE_DATA_DIR=/mise
ENV NODE_ENV=production
ENV SAYS='it'"'"'s $5 \ "now"'
ENV PATH=/app/also:/app/bin:/mise/shims:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
HEALTHCHECK NONE
ENTRYPOINT []
CMD ["/bin/bash","-c","node server.js --name 'a b'"]
`

func readPlan(t *testing.T, text string) railpackPlan {
	t.Helper()
	var plan railpackPlan
	if err := json.Unmarshal([]byte(text), &plan); err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestAPlanOfRailpackAsADockerfile(t *testing.T) {
	code := map[string]bool{
		"package.json": false, "package-lock.json": false, "Gemfile": false, "Gemfile.lock": false, "lib": true, "lib/a.rb": false, "lib[1].rb": false,
		"config": true, "config/one.exs": false,
	}
	made, err := readPlan(t, aPlan).dockerfile(code, []string{"TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	if made.dockerfile != aPlanWritten {
		got, want := strings.Split(made.dockerfile, "\n"), strings.Split(aPlanWritten, "\n")
		for i := range max(len(got), len(want)) {
			if i >= len(got) || i >= len(want) || got[i] != want[i] {
				t.Errorf("line %d:\n%s\nwant\n%s", i+1, strings.Join(got[min(i, len(got)):], "\n"), strings.Join(want[min(i, len(want)):], "\n"))
				break
			}
		}
	}
	if want := []string{"runtime:1", "builder:1", "composer:latest"}; !slices.Equal(made.images, want) {
		t.Errorf("the images are %q", made.images)
	}
	if want := []railpackAsset{{"assets/0", "[tools]\n", 0o644}, {"assets/1", "#!/bin/sh\n", 0o755}}; !slices.Equal(made.assets, want) {
		t.Errorf("the assets are %+v", made.assets)
	}
	// Podman gives it nothing of the server.
	if reasons := dockerfileAccess(made.dockerfile, made.images); len(reasons) != 0 {
		t.Errorf("it asks for %q", reasons)
	}
}

// The code can say what its plan has, so each part of it can be anything.
func TestAPlanThatCannotBeWritten(t *testing.T) {
	const whole = `{"deploy": {"base": {"image": "a"}, "inputs": [{"step": "x", "include": ["."]}]}, "steps": [%]}`
	for name, text := range map[string]string{
		"nothing":                `{}`,
		"a base that is code":    `{"deploy": {"base": {"local": true, "include": ["."]}}}`,
		"a step that is missing": strings.Replace(whole, "%", "", 1),
		"a step without a start": strings.Replace(whole, "%", `{"name": "x"}`, 1),
		"a part of a start":      strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a", "include": ["/b"]}]}`, 1),
		"a circle":               strings.Replace(whole, "%", `{"name": "x", "inputs": [{"step": "y"}]}, {"name": "y", "inputs": [{"step": "x"}]}`, 1),
		"itself":                 `{"deploy": {"base": {"step": "x"}}, "steps": [{"name": "x", "inputs": [{"step": "x"}]}]}`,
		"an image with a line":   strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a\nRUN evil"}]}`, 1),
		"an image with a space":  strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "--platform=x a"}]}`, 1),
		"a cache of nobody":      strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "caches": ["b"], "commands": [{"cmd": "b"}]}`, 1),
		"a cache with options":   `{"caches": {"b": {"directory": "/b,from=c"}}, "deploy": {"base": {"step": "x"}}, "steps": [{"name": "x", "inputs": [{"image": "a"}], "caches": ["b"]}]}`,
		"a variable with a line": strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "variables": {"A": "b\nUSER c"}}`, 1),
		"a name with a line":     strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "variables": {"A=1\nUSER": "b"}}`, 1),
		"a path with a line":     strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "commands": [{"path": "/b\nUSER c"}]}`, 1),
		"an open quote":          strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "commands": [{"cmd": "sh -c 'b"}]}`, 1),
		"a file of nobody":       strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "commands": [{"path": "/b", "name": "c"}]}`, 1),
		"an empty command":       strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}], "commands": [{}]}`, 1),
		"code that is left out":  strings.Replace(whole, "%", `{"name": "x", "inputs": [{"image": "a"}, {"local": true, "include": ["."], "exclude": ["b"]}]}`, 1),
		"something that is back": `{"deploy": {"base": {"image": "a"}, "inputs": [{"image": "b", "include": ["/c"], "exclude": ["d", "!d/e"]}]}}`,
	} {
		if made, err := readPlan(t, text).dockerfile(nil, nil); !errors.Is(err, ErrBuild) {
			t.Errorf("%s: %v\n%s", name, err, made.dockerfile)
		}
	}
	if _, err := readPlan(t, aPlan).dockerfile(nil, []string{"A B"}); !errors.Is(err, ErrBuild) {
		t.Errorf("a variable of the build without a good name: %v", err)
	}
}

func TestTheWordsOfACommand(t *testing.T) {
	for command, want := range map[string][]string{
		"npm run build":                    {"npm", "run", "build"},
		`go build -ldflags="-w -s" -o out`: {"go", "build", "-ldflags=-w -s", "-o", "out"},
		"sh -c 'a && b \"$C\" \\n'":        {"sh", "-c", `a && b "$C" \n`},
		`a "b \"c\" \\" ''`:                {"a", `b "c" \`, ""},
		"a\\ b\tc\nd":                      {"a b", "c", "d"},
		"a # the rest\nb c#d":              {"a", "b", "c#d"},
		"rm target/x*":                     {"rm", "target/x*"},
		"  ":                               nil,
	} {
		if got, err := shellWords(command); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q is %q, %v", command, got, err)
		}
	}
	for _, command := range []string{`a "b`, "a 'b", `a \`} {
		if got, err := shellWords(command); err == nil {
			t.Errorf("%q is %q", command, got)
		}
	}
}

func FuzzRailpackPlan(f *testing.F) {
	f.Add(aPlan, "TOKEN")
	f.Add(`{"deploy": {"base": {"step": "x"}}, "steps": [{"name": "x", "inputs": [{"step": "x"}]}]}`, "")
	f.Fuzz(func(t *testing.T, text, arg string) {
		var plan railpackPlan
		if json.Unmarshal([]byte(text), &plan) != nil {
			return
		}
		made, err := plan.dockerfile(map[string]bool{"a": false, "b": true}, []string{arg})
		if err != nil {
			return
		}
		// Nothing of a plan starts an instruction of its own.
		for line := range strings.Lines(made.dockerfile) {
			switch word, _, _ := strings.Cut(line, " "); word {
			case "FROM", "WORKDIR", "COPY", "RUN", "ENV", "ARG", "HEALTHCHECK", "ENTRYPOINT", "CMD":
			default:
				t.Fatalf("the line %q", line)
			}
		}
		if reasons := dockerfileAccess(made.dockerfile, nil); len(reasons) != 0 {
			t.Fatalf("it asks for %q:\n%s", reasons, made.dockerfile)
		}
	})
}

func TestTheCodeGoesInAFolder(t *testing.T) {
	code := func(_ context.Context, out io.Writer, uid, gid int) error {
		w := tar.NewWriter(out)
		for _, header := range []tar.Header{
			{Typeflag: tar.TypeDir, Name: "web/", Mode: 0o755}, {Typeflag: tar.TypeReg, Name: "web/a", Size: 1, Mode: 0o644},
			{Typeflag: tar.TypeSymlink, Name: "b", Linkname: "web/a"}, {Typeflag: tar.TypeReg, Name: "secret", Size: 1}, {Typeflag: tar.TypeReg, Name: "../c", Size: 1},
		} {
			header.Uid, header.Gid = uid, gid
			if err := w.WriteHeader(&header); err != nil {
				return err
			}
			if _, err := io.WriteString(w, "x"[:header.Size]); err != nil {
				return err
			}
		}
		return w.Close()
	}
	var out bytes.Buffer
	if err := moveCode(t.Context(), tar.NewWriter(&out), code, "code", 7, 8, func(name string, _ bool) bool { return name != "secret" }); err != nil {
		t.Fatal(err)
	}
	var names []string
	for files := tar.NewReader(&out); ; {
		header, err := files.Next()
		if err != nil {
			break
		}
		names = append(names, header.Name+header.Linkname)
		if header.Uid != 7 || header.Gid != 8 {
			t.Errorf("%s is of %d:%d", header.Name, header.Uid, header.Gid)
		}
	}
	if want := []string{"code/", "code/web/", "code/web/a", "code/bweb/a", "code/c"}; !slices.Equal(names, want) {
		t.Errorf("it has %q", names)
	}
	broken := errors.New("the code is damaged")
	if err := moveCode(t.Context(), tar.NewWriter(io.Discard), func(context.Context, io.Writer, int, int) error { return broken }, "code", 0, 0, func(string, bool) bool { return true }); !errors.Is(err, broken) {
		t.Errorf("damaged code: %v", err)
	}
}
