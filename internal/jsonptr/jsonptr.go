// Package jsonptr is contracts' one home for JSON pointers (RFC 6901): the package contracts and its reader both read and write them here.
package jsonptr

import (
	"fmt"
	"strconv"
	"strings"
)

var (
	unescape = strings.NewReplacer("~1", "/", "~0", "~")
	escape   = strings.NewReplacer("~", "~0", "/", "~1")
)

// Tokens is a JSON pointer's tokens, unescaped; none for "", the whole document. A pointer that does not start with "/" is an error.
func Tokens(p string) ([]string, error) {
	if p == "" {
		return nil, nil
	}
	if !strings.HasPrefix(p, "/") {
		return nil, fmt.Errorf("%q is not a JSON pointer", p)
	}
	tokens := strings.Split(p[1:], "/")
	for i, t := range tokens {
		tokens[i] = Unescape(t)
	}
	return tokens, nil
}

// Unescape is one token as it reads, with ~1 and ~0 undone.
func Unescape(token string) string { return unescape.Replace(token) }

// Escape is one token as a pointer writes it.
func Escape(token string) string { return escape.Replace(token) }

// Of writes tokens as a JSON pointer.
func Of(tokens ...string) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteString("/" + Escape(t))
	}
	return b.String()
}

// At is the value at p in doc, a JSON value decoded into maps and lists; found is false when nothing is there. A malformed pointer is an error.
func At(doc any, p string) (v any, found bool, err error) {
	tokens, err := Tokens(p)
	if err != nil {
		return nil, false, err
	}
	for _, t := range tokens {
		switch n := doc.(type) {
		case map[string]any:
			next, ok := n[t]
			if !ok {
				return nil, false, nil
			}
			doc = next
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(n) {
				return nil, false, nil
			}
			doc = n[i]
		default:
			return nil, false, nil
		}
	}
	return doc, true, nil
}
