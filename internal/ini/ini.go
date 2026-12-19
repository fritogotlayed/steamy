// Package ini edits INI files surgically: it changes or removes one key and
// leaves comments, spacing, line endings, key casing and a byte order mark
// exactly as they were. It is a port of the original set-ini-key.ts and
// remove-ini-key.ts.
//
// The editing is done by pure functions on strings (SetKeyInText,
// RemoveKeyInText) and thin wrappers that read and write files. That split is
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

// SetKeyInText sets key in section to value and returns the new text.
//
// An existing key (every occurrence within the target section) has only its
// value replaced. A missing key is added at the end of the section, a missing
// section is appended to the end of the file, and a missing global key is
// appended to the end of the file.
func SetKeyInText(text, section, key, value string) (string, Result) {
	hasBOM := strings.HasPrefix(text, bom)
	text = strings.TrimPrefix(text, bom)
	wasEmpty := text == ""
	eol := detectEOL(text)
	keyLower := strings.ToLower(key)
	wantSection := strings.ToLower(strings.TrimSpace(section))
	global := section == ""
	newLine := key + "=" + value

	// out holds alternating line text and line ending, like the original's
	// string array, so the insertion rules below can stay identical.
	var out []string
	var res Result

	// While inside the target section its lines are buffered, so a missing
	// key can be added at the section's end when the next header (or EOF)
	// is reached.
	var buf []string
	buffering, sectionHasKey := false, false
	var current *string // nil: before any section header

	flush := func() {
		// Insert only if the key was not found in this section, nor already
		// handled in an earlier copy of the same section.
		if !sectionHasKey && res.Updated == 0 && !res.Inserted {
			// If the section's last line has no line ending (end of file
			// without a trailing newline), add one so the new key does not
			// get glued onto it. The original produced "A=1K=v" here.
			if n := len(buf); n >= 2 && buf[n-1] == "" && buf[n-2] != "" {
				buf[n-1] = eol
			}
			buf = append(buf, newLine, eol)
			res.Inserted = true
		}
		out = append(out, buf...)
		buf, buffering, sectionHasKey = nil, false, false
	}

	for _, ln := range splitLines(text) {
		if name, ok := sectionName(ln.text); ok {
			if buffering {
				flush()
			}
			current = &name
			if !global && strings.ToLower(name) == wantSection {
				buffering = true
				buf = append(buf, ln.text, ln.eol)
			} else {
				out = append(out, ln.text, ln.eol)
			}
			continue
		}

		inScope := (global && current == nil) || (!global && current != nil && strings.ToLower(*current) == wantSection)
		content := ln.text
		if !isBlankOrComment(content) && inScope && lineKey(content) == keyLower {
			// Keep everything up to the value, replace the value. (The
			// original used String.replace with "$1" + value, which broke on
			// values containing "$".)
			content = keyPrefixRe.FindString(content) + value
			res.Updated++
			if buffering {
				sectionHasKey = true
			}
		}
		if buffering {
			buf = append(buf, content, ln.eol)
		} else {
			out = append(out, content, ln.eol)
		}
	}

	switch {
	case buffering:
		flush()
	case global && res.Updated == 0:
		lines := splitLines(text)
		endsWithEOL := len(lines) > 1 && lines[len(lines)-1].text == ""
		if !endsWithEOL && !wasEmpty {
			out = append(out, eol)
		}
		out = append(out, newLine, eol)
		res.Inserted = true
	case !global && res.Updated == 0 && !res.Inserted:
		// The section does not exist: append it. A blank line separates it
		// from earlier content, except in an empty file.
		if !wasEmpty && out[len(out)-1] != eol {
			out = append(out, eol)
		}
		out = append(out, "["+section+"]", eol, newLine, eol)
		res.Inserted = true
	}

	result := strings.Join(out, "")
	if hasBOM {
		result = bom + result
	}
	return result, res
}

// RemoveKeyInText removes every occurrence of key in section and returns the
// new text and how many lines were removed.
func RemoveKeyInText(text, section, key string) (string, int) {
	hasBOM := strings.HasPrefix(text, bom)
	text = strings.TrimPrefix(text, bom)
	keyLower := strings.ToLower(key)
	wantSection := strings.ToLower(strings.TrimSpace(section))
	global := section == ""

	var sb strings.Builder
	removed := 0
	var current *string
	for _, ln := range splitLines(text) {
		if name, ok := sectionName(ln.text); ok {
			current = &name
		} else if !isBlankOrComment(ln.text) && lineKey(ln.text) == keyLower {
			inScope := (global && current == nil) || (!global && current != nil && strings.ToLower(*current) == wantSection)
			if inScope {
				removed++
				continue
			}
		}
		sb.WriteString(ln.text)
		sb.WriteString(ln.eol)
	}
	if hasBOM {
		return bom + sb.String(), removed
	}
	return sb.String(), removed
}

// GetKeyInText returns the value of key in section (the last occurrence wins),
// with surrounding spaces trimmed.
func GetKeyInText(text, section, key string) (string, bool) {
	text = strings.TrimPrefix(text, bom)
	keyLower := strings.ToLower(key)
	wantSection := strings.ToLower(strings.TrimSpace(section))
	global := section == ""

	value, found := "", false
	var current *string
	for _, ln := range splitLines(text) {
		if name, ok := sectionName(ln.text); ok {
			current = &name
			continue
		}
		inScope := (global && current == nil) || (!global && current != nil && strings.ToLower(*current) == wantSection)
		if inScope && !isBlankOrComment(ln.text) && lineKey(ln.text) == keyLower {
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

// RemoveKey is RemoveKeyInText applied to a file. The file is only written
// (and backed up) when something was removed.
func RemoveKey(path, section, key string, opts Options) (int, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", err
	}
	updated, removed := RemoveKeyInText(string(data), section, key)
	if removed == 0 {
		return 0, "", nil
	}
	backup, err := writeWithBackup(path, data, updated, opts)
	return removed, backup, err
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
