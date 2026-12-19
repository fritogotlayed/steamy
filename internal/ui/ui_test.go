package ui

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTable(t *testing.T) {
	out := Table([]string{"AppId", "Name"}, [][]string{{"1174180", "Red Dead Redemption 2"}})
	for _, want := range []string{"AppId", "Name", "1174180", "Red Dead Redemption 2", "┌", "┘"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}

func TestSpinnerNonTerminalIsSilent(t *testing.T) {
	var buf bytes.Buffer
	s := StartSpinner(&buf, false, "Downloading")
	s.SetText("x")
	s.Stop()
	s.Stop()
	if buf.Len() != 0 {
		t.Errorf("non-terminal spinner wrote %q", buf.String())
	}
}

// lockedBuffer lets the spinner goroutine and the test share a buffer safely.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSpinnerTerminal(t *testing.T) {
	var buf lockedBuffer
	s := StartSpinner(&buf, true, "Downloading")
	time.Sleep(150 * time.Millisecond)
	s.Stop()
	s.Stop()
	out := buf.String()
	if !strings.Contains(out, "Downloading") || !strings.HasSuffix(out, "\x1b[?25h") {
		t.Errorf("unexpected spinner output %q", out)
	}
}
