package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The file is part of the image, so it must have what the image contains now.
func TestTheNoticesAreUpToDate(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "..")
	found, err := components(root)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, c := range found {
		want = append(want, c.name)
	}
	content, err := os.ReadFile(filepath.Join(root, output))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for block := range strings.SplitSeq(string(content), strings.Repeat("=", 80)+"\n") {
		names, _, _ := strings.Cut(block, strings.Repeat("-", 80))
		for line := range strings.Lines(names) {
			if name, isName := strings.CutPrefix(line, "* "); isName {
				got = append(got, strings.TrimSpace(name))
			}
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s has\n%s\nand the image has\n%s\nrun \"make notices\"", output, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(want) < 10 {
		t.Errorf("only %d components: the list is not complete", len(want))
	}
}
