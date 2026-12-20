package ini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lines(eol string, ls ...string) string { return strings.Join(ls, eol) }

// The first five cases are ported one-to-one from set-ini-key.test.ts; the
// expected output is unchanged.
func TestSetKeyInText(t *testing.T) {
	tests := []struct {
		name                    string
		in, section, key, value string
		want                    string
		wantRes                 Result
	}{
		{
			name:    "updates existing key preserving delimiter and spacing",
			in:      lines("\n", "[Video]", "Resolution :  1920x1080", "VSync=off", ""),
			section: "Video", key: "Resolution", value: "1280x720",
			want:    lines("\n", "[Video]", "Resolution :  1280x720", "VSync=off", ""),
			wantRes: Result{Updated: 1},
		},
		{
			name:    "inserts key at the end of existing section when missing",
			in:      lines("\n", "; header", "[Gameplay]", "Difficulty=Hard", "", "[Other]", "Foo=Bar", ""),
			section: "Gameplay", key: "AutoSave", value: "true",
			want:    lines("\n", "; header", "[Gameplay]", "Difficulty=Hard", "", "AutoSave=true", "[Other]", "Foo=Bar", ""),
			wantRes: Result{Inserted: true},
		},
		{
			name:    "inserts into global scope with original EOL and trailing EOL",
			in:      lines("\r\n", "Name=Game", ""),
			section: "", key: "Version", value: "1",
			want:    lines("\r\n", "Name=Game", "Version=1", ""),
			wantRes: Result{Inserted: true},
		},
		{
			name:    "appends new section and key when section missing",
			in:      "[A]\nX=1\n",
			section: "B", key: "Y", value: "2",
			want:    lines("\n", "[A]", "X=1", "", "[B]", "Y=2", ""),
			wantRes: Result{Inserted: true},
		},
		{
			name:    "preserves BOM",
			in:      "\uFEFF[S]\nK=old\n",
			section: "S", key: "K", value: "new",
			want:    "\uFEFF[S]\nK=new\n",
			wantRes: Result{Updated: 1},
		},
		// Additional coverage.
		{
			name:    "global key in a file without a trailing newline",
			in:      "Name=Game",
			section: "", key: "Version", value: "1",
			want:    "Name=Game\nVersion=1\n",
			wantRes: Result{Inserted: true},
		},
		{
			name:    "updates every occurrence of a repeated key in the section",
			in:      "[A]\nK=1\nK=2\n[B]\nK=3\n",
			section: "A", key: "K", value: "9",
			want:    "[A]\nK=9\nK=9\n[B]\nK=3\n",
			wantRes: Result{Updated: 2},
		},
		{
			name:    "section and key match case-insensitively, original casing kept",
			in:      "[settings]\nvideo.antialiasingmethod = 1\n",
			section: "Settings", key: "Video.AntiAliasingMethod", value: "0",
			want:    "[settings]\nvideo.antialiasingmethod = 0\n",
			wantRes: Result{Updated: 1},
		},
		{
			name:    "comments and other sections untouched",
			in:      "[A]\n; K=commented\nK=1\n[B]\nK=1\n",
			section: "A", key: "K", value: "2",
			want:    "[A]\n; K=commented\nK=2\n[B]\nK=1\n",
			wantRes: Result{Updated: 1},
		},
		{
			name:    "global key ignores keys inside sections",
			in:      "K=1\n[A]\nK=1\n",
			section: "", key: "K", value: "9",
			want:    "K=9\n[A]\nK=1\n",
			wantRes: Result{Updated: 1},
		},
		{
			name:    "value containing dollar signs is written literally",
			in:      "[A]\nK=1\n",
			section: "A", key: "K", value: "$1$&",
			want:    "[A]\nK=$1$&\n",
			wantRes: Result{Updated: 1},
		},
		{
			name:    "colon delimiter",
			in:      "[A]\nK: 1\n",
			section: "A", key: "K", value: "2",
			want:    "[A]\nK: 2\n",
			wantRes: Result{Updated: 1},
		},
		{
			name:    "CR-only line endings",
			in:      "[A]\rK=1\r",
			section: "A", key: "J", value: "2",
			want:    "[A]\rK=1\rJ=2\r",
			wantRes: Result{Inserted: true},
		},
		// Fixed behaviour (the original differed in these cases).
		{
			name:    "insert at end of last section without trailing newline",
			in:      "[A]\nX=1",
			section: "A", key: "Y", value: "2",
			want:    "[A]\nX=1\nY=2\n", // original: "[A]\nX=1Y=2\n"
			wantRes: Result{Inserted: true},
		},
		{
			name:    "empty file gets a section without a leading blank line",
			in:      "",
			section: "Settings", key: "Video.AntiAliasingMethod", value: "0",
			want:    "[Settings]\nVideo.AntiAliasingMethod=0\n", // original: leading "\n"
			wantRes: Result{Inserted: true},
		},
		{
			name:    "empty file gets a global key without a leading blank line",
			in:      "",
			section: "", key: "K", value: "v",
			want:    "K=v\n",
			wantRes: Result{Inserted: true},
		},
		{
			name:    "duplicate section is not given a second copy of the key",
			in:      "[A]\nK=1\n[A]\nJ=1\n",
			section: "A", key: "K", value: "2",
			want:    "[A]\nK=2\n[A]\nJ=1\n",
			wantRes: Result{Updated: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, res := SetKeyInText(tt.in, tt.section, tt.key, tt.value)
			if got != tt.want {
				t.Errorf("text =\n%q\nwant\n%q", got, tt.want)
			}
			if res != tt.wantRes {
				t.Errorf("result = %+v, want %+v", res, tt.wantRes)
			}
		})
	}
}

// Ported from remove-ini-key.test.ts.
func TestRemoveKeyInText(t *testing.T) {
	tests := []struct {
		name             string
		in, section, key string
		want             string
		wantRemoved      int
	}{
		{
			name:    "removes matching key within a section and preserves formatting",
			in:      lines("\n", "; comment", "[Graphics]", "Quality = High", "VSync=on", "", "[Audio]", "Volume=75") + "\n",
			section: "Graphics", key: "VSync",
			want:        lines("\n", "; comment", "[Graphics]", "Quality = High", "", "[Audio]", "Volume=75", ""),
			wantRemoved: 1,
		},
		{
			name:    "only removes the key from the named section",
			in:      "K=global\n[A]\nK=1\n[B]\nK=2\n",
			section: "A", key: "K",
			want:        "K=global\n[A]\n[B]\nK=2\n",
			wantRemoved: 1,
		},
		{
			name:    "key not found",
			in:      "[Section]\nOther=1\n",
			section: "Section", key: "Missing",
			want:        "[Section]\nOther=1\n",
			wantRemoved: 0,
		},
		{
			name:    "removes global key and preserves BOM and CRLF",
			in:      "\uFEFF" + lines("\r\n", "User=alice", "Theme=dark", ""),
			section: "", key: "Theme",
			want:        "\uFEFF" + lines("\r\n", "User=alice", ""),
			wantRemoved: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, removed := RemoveKeyInText(tt.in, tt.section, tt.key)
			if got != tt.want || removed != tt.wantRemoved {
				t.Errorf("RemoveKeyInText() = %q, %d; want %q, %d", got, removed, tt.want, tt.wantRemoved)
			}
		})
	}
}

func TestGetKeyInText(t *testing.T) {
	text := "\uFEFFG=top\n[Settings]\n; Video.AntiAliasingMethod=5\nVideo.AntiAliasingMethod = 0 \n[Other]\nVideo.AntiAliasingMethod=7\n"
	if v, ok := GetKeyInText(text, "settings", "video.antialiasingmethod"); !ok || v != "0" {
		t.Errorf("GetKeyInText(Settings) = %q, %v", v, ok)
	}
	if v, ok := GetKeyInText(text, "", "G"); !ok || v != "top" {
		t.Errorf("GetKeyInText(global) = %q, %v", v, ok)
	}
	if _, ok := GetKeyInText(text, "Settings", "Missing"); ok {
		t.Error("GetKeyInText found a missing key")
	}
	// The game reads the last copy of a repeated key, so steamy must too.
	if v, ok := GetKeyInText("[Settings]\nK=1\nK=0\n", "Settings", "K"); !ok || v != "0" {
		t.Errorf("GetKeyInText(repeated) = %q, %v; want the last value", v, ok)
	}
}

var fixedNow = func() time.Time { return time.Date(2026, 12, 19, 14, 55, 10, 123e6, time.UTC) }

// Ported from the BOM/backup test: a backup is made, and holds the original.
func TestSetKeyFileWithBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Settings.ini")
	original := "\uFEFF[S]\nK=old\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	res, backup, err := SetKey(path, "S", "K", "new", Options{Backup: true, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 {
		t.Errorf("Updated = %d, want 1", res.Updated)
	}
	if want := path + ".bak.2026-12-19T14:55:10.123Z"; backup != want {
		t.Errorf("backup = %s, want %s", backup, want)
	}
	assertFile(t, backup, original)
	assertFile(t, path, "\uFEFF[S]\nK=new\n")

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 kept", info.Mode().Perm())
	}
	// No temp files left behind.
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 2 {
		t.Errorf("directory has %d entries, want file + backup", len(entries))
	}
}

func TestSetKeyNoBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.ini")
	if err := os.WriteFile(path, []byte("[S]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, backup, err := SetKey(path, "S", "K", "v", Options{})
	if err != nil || backup != "" {
		t.Fatalf("SetKey() backup=%q err=%v", backup, err)
	}
	assertFile(t, path, "[S]\nK=v\n")
}

func TestSetKeyMissingFile(t *testing.T) {
	if _, _, err := SetKey(filepath.Join(t.TempDir(), "nope.ini"), "S", "K", "v", Options{}); err == nil {
		t.Error("SetKey() expected an error for a missing file")
	}
}

// Ported: removal only writes and backs up when something changed.
func TestRemoveKeyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.ini")
	if err := os.WriteFile(path, []byte("[S]\nK=1\nJ=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	removed, backup, err := RemoveKey(path, "S", "Missing", Options{Backup: true, Now: fixedNow})
	if err != nil || removed != 0 || backup != "" {
		t.Fatalf("RemoveKey(missing) = %d, %q, %v", removed, backup, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Error("RemoveKey wrote a backup although nothing changed")
	}

	removed, backup, err = RemoveKey(path, "S", "K", Options{Backup: true, Now: fixedNow})
	if err != nil || removed != 1 || backup == "" {
		t.Fatalf("RemoveKey() = %d, %q, %v", removed, backup, err)
	}
	assertFile(t, path, "[S]\nJ=2\n")
	assertFile(t, backup, "[S]\nK=1\nJ=2\n")
}

func TestGetKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.ini")
	if err := os.WriteFile(path, []byte("[S]\nK=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := GetKey(path, "S", "K"); err != nil || !ok || v != "1" {
		t.Errorf("GetKey() = %q, %v, %v", v, ok, err)
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", filepath.Base(path), got, want)
	}
}
