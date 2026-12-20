// Package ini edits INI files surgically: it changes one key and leaves
// comments, spacing, line endings, key casing and a byte order mark exactly as
// they were. It is a port of the original set-ini-key.ts.
//
// The editing is done by pure functions on strings (SetKeyInText,
// GetKeyInText) and thin wrappers that read and write files. That split is
// the Go-friendly replacement for the original tests, which stubbed
// Deno.readTextFile: the pure functions need no stubbing at all.
//
// Matching rules, unchanged from the original:
//   - Section and key names match case-insensitively.
//   - Section "" means the global area before any [section] header.
//   - A new key is written as key=value.
package ini

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const bom = "\uFEFF"

var (
	sectionRe = regexp.MustCompile(`^\s*\[(.*?)\]\s*$`)
	commentRe = regexp.MustCompile(`^\s*[;#]`)
	// keyRe captures the key; keyPrefixRe captures everything up to the value
	// (indentation, key, spaces, delimiter, spaces) so it can be kept.
	keyRe       = regexp.MustCompile(`^\s*([^=:#\s][^=:#]*)\s*[:=]`)
	keyPrefixRe = regexp.MustCompile(`^\s*[^=:#\s][^=:#]*\s*[:=]\s*`)
	eolRe       = regexp.MustCompile(`\r\n|\n|\r`)
)

// line is one line of the file and the line ending that followed it. The last
// line always has an empty eol (it is "" when the file ends with a newline).
type line struct {
	text, eol string
}

// splitLines splits text into lines, keeping each line's own ending so the
// file can be rebuilt byte for byte.
func splitLines(text string) []line {
	var lines []line
	start := 0
	for _, loc := range eolRe.FindAllStringIndex(text, -1) {
		lines = append(lines, line{text[start:loc[0]], text[loc[0]:loc[1]]})
		start = loc[1]
	}
	return append(lines, line{text[start:], ""})
}

// detectEOL returns the file's first line ending, or "\n" when it has none.
func detectEOL(text string) string {
	if m := eolRe.FindString(text); m != "" {
		return m
	}
	return "\n"
}

func isBlankOrComment(s string) bool {
	return strings.TrimSpace(s) == "" || commentRe.MatchString(s)
}

// lineKey returns the lower-cased key of a key=value line, or "" if the line
// is not one.
func lineKey(s string) string {
	m := keyRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(m[1]))
}

// sectionName returns the section a header line opens, and whether it is one.
func sectionName(s string) (string, bool) {
	m := sectionRe.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return strings.TrimSpace(m[1]), true
}

// Result reports what SetKey did.
type Result struct {
	Updated  int  // existing lines whose value was replaced
	Inserted bool // a new key line was added
}

// target identifies the key an edit or lookup is aimed at. Section and key
// names match case-insensitively; an empty section means the global area
// before the first header.
type target struct {
	section string // lower-cased, trimmed
	key     string // lower-cased
	global  bool
}

func newTarget(section, key string) target {
	return target{
		section: strings.ToLower(strings.TrimSpace(section)),
		key:     strings.ToLower(key),
		global:  section == "",
	}
}

// isSection reports whether a header named name opens the target section.
func (t target) isSection(name string) bool {
	return !t.global && strings.ToLower(name) == t.section
}

// inScope reports whether lines under the header current (nil: before any
// header) belong to the target section.
func (t target) inScope(current *string) bool {
	if current == nil {
		return t.global
	}
	return t.isSection(*current)
}

// matches reports whether line is a key=value line for the target key.
func (t target) matches(line string) bool {
	return !isBlankOrComment(line) && lineKey(line) == t.key
}

// SetKeyInText sets key in section to value and returns the new text.
//
// An existing key (every occurrence within the target section) has only its
// value replaced. A missing key is added at the end of the section, a missing
// section is appended to the end of the file, and a missing global key is
// added before the first section header (at the end of a file with none).
func SetKeyInText(text, section, key, value string) (string, Result) {
	hasBOM := strings.HasPrefix(text, bom)
	text = strings.TrimPrefix(text, bom)
	lines := splitLines(text)
	// Whether the key exists anywhere in scope decides up front if a new line
	// is needed: when a section appears twice, the key may be only in the
	// later copy, and the earlier copy must not get one of its own.
	_, present := GetKeyInText(text, section, key)
	s := &setter{
		target:  newTarget(section, key),
		eol:     detectEOL(text),
		newLine: key + "=" + value,
		insert:  !present,
	}

	var current *string // nil: before any section header
	for _, ln := range lines {
		if name, ok := sectionName(ln.text); ok {
			current = &name
			s.header(name, ln)
			continue
		}
		content := ln.text
		if s.inScope(current) && s.matches(content) {
			// Keep everything up to the value, replace the value. (The
			// original used String.replace with "$1" + value, which broke on
			// values containing "$".)
			content = keyPrefixRe.FindString(content) + value
			s.res.Updated++
		}
		s.emit(content, ln.eol)
	}
	s.finish(lines, section, text == "")

	result := strings.Join(s.out, "")
	if hasBOM {
		result = bom + result
	}
	return result, s.res
}

// setter holds SetKeyInText's state while it walks the file.
//
// out holds alternating line text and line ending, like the original's string
// array, so the insertion rules stay identical. While inside the target
// section its lines are buffered in buf, so a missing key can be added at the
// section's end when the next header (or EOF) is reached.
type setter struct {
	target
	eol, newLine string
	out, buf     []string
	buffering    bool
	insert       bool // the key is missing everywhere in scope: add it once
	res          Result
}

func (s *setter) emit(text, eol string) {
	if s.buffering {
		s.buf = append(s.buf, text, eol)
	} else {
		s.out = append(s.out, text, eol)
	}
}

// header handles a section header line: it closes a buffered target section
// and starts buffering if this header opens one. A missing global key goes in
// before the first header, since anything after it belongs to a section.
func (s *setter) header(name string, ln line) {
	if s.global && s.insert && !s.res.Inserted {
		s.insertGlobal()
	}
	if s.buffering {
		s.flush()
	}
	s.buffering = s.isSection(name)
	s.emit(ln.text, ln.eol)
}

// flush writes the buffered target section, adding the key at its end if it
// is missing and was not already added to an earlier copy of the section.
func (s *setter) flush() {
	if s.insert && !s.res.Inserted {
		// If the section's last line has no line ending (end of file without
		// a trailing newline), add one so the new key does not get glued onto
		// it. The original produced "A=1K=v" here.
		if n := len(s.buf); n >= 2 && s.buf[n-1] == "" && s.buf[n-2] != "" {
			s.buf[n-1] = s.eol
		}
		s.buf = append(s.buf, s.newLine, s.eol)
		s.res.Inserted = true
	}
	s.out = append(s.out, s.buf...)
	s.buf, s.buffering = nil, false
}

// insertGlobal adds the key at the end of the global area, before any blank
// lines that separate it from the first section.
func (s *setter) insertGlobal() {
	i := len(s.out)
	for i >= 2 && strings.TrimSpace(s.out[i-2]) == "" {
		i -= 2
	}
	s.out = append(s.out[:i], append([]string{s.newLine, s.eol}, s.out[i:]...)...)
	s.res.Inserted = true
}

// finish handles end of file: a buffered section is flushed, and a key or
// section that was never found is appended.
func (s *setter) finish(lines []line, section string, wasEmpty bool) {
	switch {
	case s.buffering:
		s.flush()
	case s.global && s.insert && !s.res.Inserted:
		endsWithEOL := len(lines) > 1 && lines[len(lines)-1].text == ""
		if !endsWithEOL && !wasEmpty {
			s.out = append(s.out, s.eol)
		}
		s.out = append(s.out, s.newLine, s.eol)
		s.res.Inserted = true
	case !s.global && s.insert && !s.res.Inserted:
		// The section does not exist: append it, starting on a new line. When
		// the file ends with a newline this leaves a blank line before it.
		if !wasEmpty && s.out[len(s.out)-1] != s.eol {
			s.out = append(s.out, s.eol)
		}
		s.out = append(s.out, "["+section+"]", s.eol, s.newLine, s.eol)
		s.res.Inserted = true
	}
}

// GetKeyInText returns the value of key in section (the last occurrence wins),
// with surrounding spaces trimmed.
func GetKeyInText(text, section, key string) (string, bool) {
	text = strings.TrimPrefix(text, bom)
	t := newTarget(section, key)

	value, found := "", false
	var current *string
	for _, ln := range splitLines(text) {
		if name, ok := sectionName(ln.text); ok {
			current = &name
			continue
		}
		if t.inScope(current) && t.matches(ln.text) {
			value = strings.TrimSpace(strings.TrimPrefix(ln.text, keyPrefixRe.FindString(ln.text)))
			found = true
		}
	}
	return value, found
}

// Options controls file writes.
type Options struct {
	// Backup copies the original file to <path>.bak.<timestamp> before
	// writing.
	Backup bool
	// Now returns the time used in backup names. Defaults to time.Now; tests
	// set it to get a predictable name.
	Now func() time.Time
}

// SetKey is SetKeyInText applied to a file. It returns the backup path, if
// one was made.
func SetKey(path, section, key, value string, opts Options) (Result, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, "", err
	}
	updated, res := SetKeyInText(string(data), section, key, value)
	backup, err := writeWithBackup(path, data, updated, opts)
	return res, backup, err
}

// GetKey is GetKeyInText applied to a file.
func GetKey(path, section, key string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	v, ok := GetKeyInText(string(data), section, key)
	return v, ok, nil
}

// BackupSuffixLayout formats backup timestamps like the original's
// Date.toISOString(), e.g. 2026-12-19T14:55:10.123Z.
const BackupSuffixLayout = "2006-01-02T15:04:05.000Z"

// writeWithBackup optionally saves the original bytes, then replaces the file.
//
// The new content is written to a temporary file in the same directory and
// renamed over the original. A rename is atomic on Linux, so a crash or full
// disk can never leave a half-written config behind (the original wrote in
// place).
func writeWithBackup(path string, original []byte, content string, opts Options) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	mode := info.Mode().Perm()

	backup := ""
	if opts.Backup {
		now := time.Now
		if opts.Now != nil {
			now = opts.Now
		}
		backup = path + ".bak." + now().UTC().Format(BackupSuffixLayout)
		if err := os.WriteFile(backup, original, mode); err != nil {
			return "", err
		}
	}
	return backup, atomicWrite(path, []byte(content), mode)
}

func atomicWrite(path string, data []byte, mode os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	// If anything below fails, remove the temp file. Named result `err` lets
	// this deferred function see the error being returned.
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
