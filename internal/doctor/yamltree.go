package doctor

// This file is the one read every workflow check here makes of a workflow or
// action file: the node tree go.yaml.in/yaml/v3 parses (DESIGN §7, "The pin
// scan reads the YAML node tree a parser builds"). The checks read nodes and
// never decode into values, so the tree holds what the file spells: an alias
// is a node pointing at its anchor, a merge key `<<` is a key nothing merged,
// and a key written twice is two entries.
//
// Do not read a workflow file as text beside it. The line reader this replaced
// answered zero references for valid YAML it misread in three inspections out
// of four (t-tv6g); a file the parser refuses is could-not-run, never searched
// (DESIGN §7, "A file the parser refuses is could-not-run").

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"

	"go.yaml.in/yaml/v3"
)

// parseYAML returns the documents of the file at path, whose bytes are body.
// A file of comments or of nothing is no document and no error. The error
// names the path: the parser's own names no file, and a line only for some of
// its refusals.
func parseYAML(path, body string) ([]*yaml.Node, error) {
	dec := yaml.NewDecoder(strings.NewReader(body))
	var docs []*yaml.Node
	for {
		doc := new(yaml.Node)
		switch err := dec.Decode(doc); {
		case errors.Is(err, io.EOF):
			return docs, nil
		case err != nil:
			return nil, fmt.Errorf("%s is not YAML doctor can parse: %w", path, err)
		}
		docs = append(docs, doc)
	}
}

// mappings yields every mapping node of docs once, in file order. An alias is
// not followed: the mapping it names is yielded where it is written.
func mappings(docs []*yaml.Node) iter.Seq[*yaml.Node] {
	return func(yield func(*yaml.Node) bool) {
		var walk func(*yaml.Node) bool
		walk = func(n *yaml.Node) bool {
			if n.Kind == yaml.MappingNode && !yield(n) {
				return false
			}
			for _, child := range n.Content {
				if !walk(child) {
					return false
				}
			}
			return true
		}
		for _, doc := range docs {
			if !walk(doc) {
				return
			}
		}
	}
}

// resolved returns the node n stands for: an alias's anchor, else n itself.
func resolved(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// entries yields each entry of mapping m as the file writes it: the key node
// and the value node. A node that is no mapping has none — a sequence's items
// are not pairs.
func entries(m *yaml.Node) iter.Seq2[*yaml.Node, *yaml.Node] {
	return func(yield func(key, value *yaml.Node) bool) {
		if m.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if !yield(m.Content[i], m.Content[i+1]) {
				return
			}
		}
	}
}

// keyed yields, for every entry of m whose key is the scalar name, the key
// node as written (its Line is where the entry stands) and the value with its
// alias resolved. Every such entry: a key written twice is yielded twice.
func keyed(m *yaml.Node, name string) iter.Seq2[*yaml.Node, *yaml.Node] {
	return func(yield func(key, value *yaml.Node) bool) {
		for key, value := range entries(m) {
			if k := resolved(key); k.Kind == yaml.ScalarNode && k.Value == name {
				if !yield(key, resolved(value)) {
					return
				}
			}
		}
	}
}

// scalarEntries yields the entries of m whose key is a scalar: the key's value
// and the entry's value, each alias resolved. A collection used as a key names
// nothing a check asks for.
func scalarEntries(m *yaml.Node) iter.Seq2[string, *yaml.Node] {
	return func(yield func(key string, value *yaml.Node) bool) {
		for key, value := range entries(m) {
			if k := resolved(key); k.Kind == yaml.ScalarNode {
				if !yield(k.Value, resolved(value)) {
					return
				}
			}
		}
	}
}

// isMergeKey reports whether key, a mapping's key node as the file writes it,
// is the merge key. The parser tags a plain `<<` key !!merge and merges nothing
// into the node tree; a quoted "<<" is a string key and no merge. An alias of
// an anchored `<<` is that key (PyYAML merges through one), so the key's alias
// is resolved as every other reader here resolves it.
func isMergeKey(key *yaml.Node) bool {
	k := resolved(key)
	return k.Kind == yaml.ScalarNode && k.Tag == "!!merge"
}

// mergeLine returns the line of m's first merge key, 0 when it has none.
func mergeLine(m *yaml.Node) int {
	for key := range entries(m) {
		if isMergeKey(key) {
			return key.Line
		}
	}
	return 0
}
