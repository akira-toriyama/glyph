// Command commentonly reads the paths of Go files on stdin and prints each one that
// differs between two trees in nothing but comments and blank lines, so that the
// compiler makes the same code of both. scripts/mutations.sh asks it which changed
// files leave a ledger row's verdict alone.
//
//	commentonly <tree before> <tree after> <paths
//
// Go's own scanner reads the files, because a line does not show what it is: inside a
// raw string a blank line and a line that opens with // are both data. Every doubt
// answers "differs", which costs the caller time and never a verdict: a file that is
// missing from a tree, that does not scan, or that holds a comment the toolchain reads.
package main

import (
	"bufio"
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// toolchainComment matches a comment that go build, go vet or go test acts on: a
// directive, a build constraint (a malformed one too), a line directive, the output
// an example must print.
var toolchainComment = regexp.MustCompile(`^//go:|^/[/*]line |\+build|(?i:output:)`)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: commentonly <tree before> <tree after> <paths")
		os.Exit(2)
	}
	paths := bufio.NewScanner(os.Stdin)
	for paths.Scan() {
		before, okBefore := code(filepath.Join(os.Args[1], paths.Text()))
		after, okAfter := code(filepath.Join(os.Args[2], paths.Text()))
		if okBefore && okAfter && slices.Equal(before, after) {
			fmt.Println(paths.Text())
		}
	}
	if err := paths.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "commentonly: reading the paths:", err)
		os.Exit(1)
	}
}

// code returns the tokens of the Go file at path, comments left out, and false for a
// file whose comments cannot be left out.
func code(path string) ([]string, bool) {
	src, err := os.ReadFile(path) // #nosec G304 -- a path of the two trees the caller names
	if err != nil {
		return nil, false
	}
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile(path, -1, len(src)), src, nil, scanner.ScanComments)
	var tokens []string
	for {
		_, tok, lit := s.Scan()
		switch {
		case tok == token.EOF:
			return tokens, s.ErrorCount == 0
		case tok == token.COMMENT:
			if toolchainComment.MatchString(lit) {
				return nil, false
			}
			continue
		case tok == token.SEMICOLON:
			lit = "" // ";" where it is written, a newline where the scanner put it in
		case lit == `"C"`:
			return nil, false // the comment above import "C" is C code
		}
		tokens = append(tokens, tok.String()+" "+lit)
	}
}
