// Package vdf parses Valve's text KeyValues format, used by Steam for files
// such as appmanifest_*.acf, libraryfolders.vdf, config.vdf and
// compatibilitytool.vdf.
//
// The format is a tree of quoted (or bare) keys whose values are either a
// string or a nested object in braces:
//
//	"AppState"
//	{
//		"appid"		"1174180"
//		"name"		"Red Dead Redemption 2"
//	}
//
// Unlike the original TypeScript parser, which worked line by line and needed
// every brace on its own line, this one tokenizes the input. That makes it
// tolerant of `//` comments, braces on the same line as their key, escaped
// quotes and `[$WIN32]`-style conditionals, all of which appear in real files.
package vdf

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrEmpty is returned when the input holds no data at all.
var ErrEmpty = errors.New("vdf: input is empty")

// Object is an ordered list of key/value entries. Order is kept because some
// files (libraryfolders.vdf) are easier to reason about in file order.
type Object struct {
	Entries []Entry
}

// Entry is one key in an Object. Exactly one of Value or Object is meaningful:
// Object is non-nil when the entry holds a nested block.
type Entry struct {
	Key    string
	Value  string
	Object *Object
}

// Get returns the entry for key. Steam treats keys case-insensitively (for
// example "Valve" and "valve" both appear in the wild), so lookup does too.
// When a key repeats, the last one wins, as it did in the original parser.
func (o *Object) Get(key string) (Entry, bool) {
	if o == nil {
		return Entry{}, false
	}
	for i := len(o.Entries) - 1; i >= 0; i-- {
		if strings.EqualFold(o.Entries[i].Key, key) {
			return o.Entries[i], true
		}
	}
	return Entry{}, false
}

// Lookup walks a path of keys and returns the nested object at its end.
func (o *Object) Lookup(path ...string) (*Object, bool) {
	cur := o
	for _, key := range path {
		e, ok := cur.Get(key)
		if !ok || e.Object == nil {
			return nil, false
		}
		cur = e.Object
	}
	return cur, true
}

// String returns the string value at the end of a path of keys.
func (o *Object) String(path ...string) (string, bool) {
	if len(path) == 0 {
		return "", false
	}
	parent, ok := o.Lookup(path[:len(path)-1]...)
	if !ok {
		return "", false
	}
	e, ok := parent.Get(path[len(path)-1])
	if !ok || e.Object != nil {
		return "", false
	}
	return e.Value, true
}

// ParseFile reads and parses a VDF/ACF file.
func ParseFile(path string) (*Object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	obj, err := Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return obj, nil
}

// Parse parses VDF text into an Object.
func Parse(body string) (*Object, error) {
	if strings.TrimSpace(body) == "" {
		return nil, ErrEmpty
	}
	p := &parser{lex: lexer{src: body, line: 1}}
	obj, err := p.parseObject(true)
	if err != nil {
		return nil, err
	}
	return obj, nil
}

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokString
	tokOpen
	tokClose
	tokConditional
)

type token struct {
	kind tokenKind
	text string
	line int
}

type parser struct {
	lex lexer
}

// parseObject reads key/value pairs until a closing brace, or until EOF when
// top is true.
func (p *parser) parseObject(top bool) (*Object, error) {
	obj := &Object{}
	for {
		tok, err := p.next()
		if err != nil {
			return nil, err
		}
		switch tok.kind {
		case tokEOF:
			if top {
				return obj, nil
			}
			return nil, fmt.Errorf("vdf: line %d: unexpected end of input, missing '}'", tok.line)
		case tokClose:
			if top {
				return nil, fmt.Errorf("vdf: line %d: unexpected '}'", tok.line)
			}
			return obj, nil
		case tokString:
			entry, err := p.parseValue(tok.text)
			if err != nil {
				return nil, err
			}
			obj.Entries = append(obj.Entries, entry)
		default:
			return nil, fmt.Errorf("vdf: line %d: expected a key, got %q", tok.line, tok.text)
		}
	}
}

func (p *parser) parseValue(key string) (Entry, error) {
	tok, err := p.next()
	if err != nil {
		return Entry{}, err
	}
	switch tok.kind {
	case tokOpen:
		child, err := p.parseObject(false)
		if err != nil {
			return Entry{}, err
		}
		return Entry{Key: key, Object: child}, nil
	case tokString:
		return Entry{Key: key, Value: tok.text}, nil
	default:
		return Entry{}, fmt.Errorf("vdf: line %d: expected a value for %q", tok.line, key)
	}
}

// next returns the next token, skipping `[$PLATFORM]` conditionals. We do not
// evaluate them: Steam's own Linux files do not rely on them.
func (p *parser) next() (token, error) {
	for {
		tok, err := p.lex.next()
		if err != nil || tok.kind != tokConditional {
			return tok, err
		}
	}
}

type lexer struct {
	src  string
	pos  int
	line int
}

func (l *lexer) next() (token, error) {
	l.skipSpaceAndComments()
	if l.pos >= len(l.src) {
		return token{kind: tokEOF, line: l.line}, nil
	}
	c := l.src[l.pos]
	switch c {
	case '{':
		l.pos++
		return token{kind: tokOpen, text: "{", line: l.line}, nil
	case '}':
		l.pos++
		return token{kind: tokClose, text: "}", line: l.line}, nil
	case '"':
		return l.quoted()
	case '[':
		end := strings.IndexByte(l.src[l.pos:], ']')
		if end < 0 {
			return token{}, fmt.Errorf("vdf: line %d: unterminated conditional", l.line)
		}
		text := l.src[l.pos : l.pos+end+1]
		l.pos += end + 1
		return token{kind: tokConditional, text: text, line: l.line}, nil
	default:
		return l.bare(), nil
	}
}

func (l *lexer) skipSpaceAndComments() {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == '\n':
			l.line++
			l.pos++
		case c == ' ' || c == '\t' || c == '\r':
			l.pos++
		case c == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/':
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
		case c == 0xEF && strings.HasPrefix(l.src[l.pos:], "\uFEFF"):
			l.pos += len("\uFEFF")
		default:
			return
		}
	}
}

// quoted reads a "..." string, handling the escapes Steam writes: \\ \" \n \t.
func (l *lexer) quoted() (token, error) {
	startLine := l.line
	l.pos++ // opening quote
	var sb strings.Builder
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch c {
		case '"':
			l.pos++
			return token{kind: tokString, text: sb.String(), line: startLine}, nil
		case '\\':
			if l.pos+1 < len(l.src) {
				switch esc := l.src[l.pos+1]; esc {
				case '\\', '"':
					sb.WriteByte(esc)
				case 'n':
					sb.WriteByte('\n')
				case 't':
					sb.WriteByte('\t')
				default:
					// Unknown escape: keep it literally.
					sb.WriteByte('\\')
					sb.WriteByte(esc)
				}
				l.pos += 2
				continue
			}
		case '\n':
			l.line++
		}
		sb.WriteByte(c)
		l.pos++
	}
	return token{}, fmt.Errorf("vdf: line %d: unterminated string", startLine)
}

// bare reads an unquoted token, which ends at whitespace, a brace or a quote.
func (l *lexer) bare() token {
	start := l.pos
	for l.pos < len(l.src) {
		switch l.src[l.pos] {
		case ' ', '\t', '\r', '\n', '{', '}', '"':
			return token{kind: tokString, text: l.src[start:l.pos], line: l.line}
		}
		l.pos++
	}
	return token{kind: tokString, text: l.src[start:l.pos], line: l.line}
}
