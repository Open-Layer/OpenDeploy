package compose

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const small = "services: {web: {image: a}}\n"

// A small text can ask for a huge amount of work, and the parser would do it.
func TestLoadRefusesTextsThatGrow(t *testing.T) {
	doubling := "V0=0123456789\n"
	for i := 1; i <= 60; i++ {
		doubling += fmt.Sprintf("V%d=${V%d}${V%d}\n", i, i-1, i-1)
	}
	var many strings.Builder
	for i := range maxVariables + 1 {
		fmt.Fprintf(&many, "V%d=1\n", i)
	}
	nested := func(n int) string { return strings.Repeat("${A:-", n) + strings.Repeat("}", n) }
	command := func(text string) string { return "services: {web: {image: a, command: ['" + text + "']}}\n" }

	for name, c := range map[string]struct {
		file, variables string
		inVariables     bool
	}{
		"variables that double":       {small, doubling, true},
		"too many variables":          {small, many.String(), true},
		"variables, too long":         {small, "A=" + strings.Repeat("x", maxText), true},
		"variables inside variables":  {small, "A=" + nested(20000), true},
		"file, too long":              {small + "# " + strings.Repeat("x", maxText), "", false},
		"a long variable, many times": {command(strings.Repeat("${A}", 1600)), "A=" + strings.Repeat("x", 64<<10), false},
		"defaults inside defaults":    {command(nested(20000)), "", false},
		"a long text, many times": {
			"x-a: &a '" + strings.Repeat("$$", 8<<10) + "'\nx-b: [" + strings.Repeat("*a, ", 4000) + "*a]\n" + small, "", false},
		"a list, many times": {
			"x-a: &a [" + strings.Repeat("1, ", 50) + "1]\nx-b: [" + strings.Repeat("*a, ", 4000) + "*a]\n" + small, "", false},
		"a range of ports":      {"services: {web: {image: a, ports: ['1-65535:1-65535']}}", "", false},
		"a range of a job":      {small + "jobs: {j: {image: a, ports: ['1-65535']}}", "", false},
		"a range in a variable": {"services: {web: {image: a, ports: ['127.0.0.1:${P}:${P}/udp']}}", "P=1-65535", false},
		"many ranges":           {"services: {web: {image: a, ports: ['1-400', '1000-1400', '2000-2400']}}", "", false},
		"a long name, many values": {
			"x-a:\n  " + strings.Repeat("n", 100<<10) + ": [" + strings.Repeat("1, ", 20000) + "1]\n" + small, "", false},
		"a long name that repeats another": {
			"x-n: &n " + strings.Repeat("n", 1000) + "\nx-a: {" + strings.Repeat("*n : {", 200) + "a: [" + strings.Repeat("1, ", 20000) + "1]" + strings.Repeat("}", 200) + "}\n" + small, "", false},
		"defaults before many braces":  {command(strings.Repeat("${A:-}", 1000) + strings.Repeat("}", 54000)), "", false},
		"defaults without their names": {command(strings.Repeat("${A:-}", 3300)), "", false},
		"defaults in the variables":    {small, "A=" + strings.Repeat("${B:-}", 3300), true},
		"many documents":               {"x-a: [" + strings.Repeat("1, ", 500) + "1]\n" + small + strings.Repeat("---\nx-b: 1\n", 5000), "", false},
	} {
		start := time.Now()
		_, err := Load(context.Background(), Source{Name: "shop", File: c.file, Variables: c.variables})
		if spent := time.Since(start); spent > patience {
			t.Errorf("%s: it needed %s", name, spent)
		}
		var invalid *Error
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != CodeTooLarge || invalid.InVariables != c.inVariables {
			t.Errorf("%s: %+v", name, err)
		}
	}
}

// What is just inside the limits ends in a time that a person can wait: patience,
// which is longer with the race detector.
func TestLoadEndsWithTheLargestTexts(t *testing.T) {
	if testing.Short() {
		t.Skip("it is slow")
	}
	list := strings.Repeat("1, ", 50) + "1"
	for name, file := range map[string]string{
		"values":         "x-a: &a [" + list + "]\nx-b: [" + strings.Repeat("*a, ", 940) + "*a]\n" + small,
		"search":         "x-a: &a '" + strings.Repeat("$$", 8<<10) + "'\nx-b: [" + strings.Repeat("*a, ", 5) + "*a]\n" + small,
		"variables":      "services: {web: {image: a, command: ['" + strings.Repeat("${A}", 16000) + "']}}\n",
		"defaults":       "x-a: '" + strings.Repeat("${A:-}", 1600) + "'\n" + small,
		"names":          "x-a:\n  " + strings.Repeat("n", 1000) + ": [" + strings.Repeat("1, ", 16000) + "1]\n" + small,
		"nested, inside": "x-a: '" + strings.Repeat("${A:-", 700) + strings.Repeat("}", 700) + "'\n" + small,
	} {
		start := time.Now()
		_, err := Load(context.Background(), Source{Name: "shop", File: file, Variables: "A=1"})
		if err != nil {
			t.Errorf("%s: %.200v", name, err)
		}
		t.Logf("%s: %s", name, time.Since(start).Round(time.Millisecond))
		if spent := time.Since(start); spent > patience {
			t.Errorf("%s: it needed %s", name, spent)
		}
	}
}

// The parser decodes these after the limits, so they could hide anything.
func TestLoadRefusesATextThatIsNotWrittenAsItIs(t *testing.T) {
	for name, file := range map[string]string{
		"a value":       small + "x-a: !!binary JHtBfQ==\n",
		"a long tag":    small + "x-a: !<tag:yaml.org,2002:binary> JHtBfQ==\n",
		"in a list":     small + "x-a: [1, !!binary JHtBfQ==]\n",
		"a name":        small + "x-a: {!!binary JHtBfQ==: 1}\n",
		"a part of two": small + "---\nx-a: !!binary JHtBfQ==\n",
	} {
		_, err := Load(context.Background(), Source{Name: "shop", File: file})
		var invalid *Error
		if !errors.As(err, &invalid) || invalid.InVariables || !strings.HasPrefix(invalid.Detail, "line ") || !strings.Contains(invalid.Detail, "!!binary") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := ReadTemplate(context.Background(), file); !errors.As(err, &invalid) {
			t.Errorf("%s, as a template: %v", name, err)
		}
	}
}

// Whoever closes the page does not keep its place in the line.
func TestLoadWaitsForItsTurn(t *testing.T) {
	var release []func()
	for range readersAtOnce {
		done, err := turn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		release = append(release, done)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := Load(ctx, Source{Name: "shop", File: small}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a text does not wait: %v", err)
	}
	if _, err := ReadTemplate(ctx, small); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a template does not wait: %v", err)
	}
	for _, done := range release {
		done()
	}
	if _, err := Load(context.Background(), Source{Name: "shop", File: small}); err != nil {
		t.Error(err)
	}
}

func TestLoadAcceptsALargeStack(t *testing.T) {
	var file strings.Builder
	file.WriteString("x-common: &common\n  restart: always\n  environment: {A: '${A}', B: '${B:-none}', C: 'http://${A}/'}\n  labels: {team: shop, tier: web}\nservices:\n")
	for i := range maxServices {
		fmt.Fprintf(&file, "  s%d:\n    <<: *common\n    image: registry.example.com/shop/s%d:${TAG}\n    ports: ['%d:80']\n    volumes: ['data:/data']\n", i, i, 8000+i)
	}
	file.WriteString("volumes: {data: }\nconfigs: {script: {content: '" + strings.Repeat("echo $$HOME; ", 2000) + "'}}\n")
	start := time.Now()
	stack := load(t, file.String(), "TAG=1\nA=a.example.com\n")
	if len(stack.Spec.Services) != maxServices {
		t.Errorf("%d services", len(stack.Spec.Services))
	}
	t.Logf("%d KB in %s", file.Len()>>10, time.Since(start).Round(time.Millisecond))
}
