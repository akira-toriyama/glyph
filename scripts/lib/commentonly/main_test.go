package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestCodeSeesPastCommentsAlone: a change that commentonly calls comment-only is one
// scripts/mutations.sh measures no row for, so each change below that can move a
// verdict has to read as a change of the code.
func TestCodeSeesPastCommentsAlone(t *testing.T) {
	const before = "// Package p answers.\npackage p\n\n// F is one.\nfunc F() string {\n\treturn `one\n\n// two\n`\n}\n"

	// A file whose code cannot be read answers "differs" to everything, so without
	// this the cases that want false would pass over a reader that reads nothing.
	if !sameCode(t, before, before) {
		t.Fatal("a file differs from itself")
	}

	for _, c := range []struct {
		name, after string
		same        bool
	}{
		{
			name:  "comments and blank lines edited, added and removed",
			after: "package p\n\n\n// F is the first number.\n//\n// It has no second.\nfunc F() string { // one\n\n\treturn /* here */ `one\n\n// two\n`\n}\n\n// The end.\n",
			same:  true,
		},
		{
			name:  "a literal",
			after: "// Package p answers.\npackage p\n\n// F is one.\nfunc F() string {\n\treturn `two\n\n// two\n`\n}\n",
		},
		{
			name:  "a blank line inside a raw string",
			after: "// Package p answers.\npackage p\n\n// F is one.\nfunc F() string {\n\treturn `one\n// two\n`\n}\n",
		},
		{
			name:  "what looks like a comment inside a raw string",
			after: "// Package p answers.\npackage p\n\n// F is one.\nfunc F() string {\n\treturn `one\n\n// three\n`\n}\n",
		},
		{
			name:  "code commented out",
			after: "// Package p answers.\npackage p\n\n// F is one.\n// func F() string {\n//\treturn `one\n//\n// two\n// `\n// }\n",
		},
		{
			name:  "a build constraint",
			after: "//go:build ignore\n\n" + before,
		},
		{
			name:  "a build constraint vet refuses",
			after: "// needs +build ignore\n\n" + before,
		},
		{
			name:  "a line directive",
			after: "//line q.go:1\n" + before,
		},
		{
			name:  "an example's output",
			after: before + "\n// Output: one\n",
		},
		{
			name:  "a file that does not scan",
			after: before + "\n/* never closed\n",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := sameCode(t, before, c.after); got != c.same {
				t.Errorf("the same code: %v, want %v", got, c.same)
			}
		})
	}

	t.Run("the C code above import C", func(t *testing.T) {
		if sameCode(t, "package p\n\n// int one(void) { return 1; }\nimport \"C\"\n", "package p\n\n// int one(void) { return 2; }\nimport \"C\"\n") {
			t.Error("an edited cgo preamble reads as a comment")
		}
	})
}

// sameCode reports whether commentonly would print a file that goes from before to after.
func sameCode(t *testing.T, before, after string) bool {
	t.Helper()
	dir := t.TempDir()
	read := func(name, src string) ([]string, bool) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return code(path)
	}
	a, okBefore := read("before.go", before)
	b, okAfter := read("after.go", after)
	return okBefore && okAfter && slices.Equal(a, b)
}
