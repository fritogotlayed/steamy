package ui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/huh"
)

func TestMapAbort(t *testing.T) {
	if err := mapAbort(huh.ErrUserAborted); !errors.Is(err, ErrCancelled) {
		t.Errorf("mapAbort(ErrUserAborted) = %v, want ErrCancelled", err)
	}
	other := errors.New("boom")
	if err := mapAbort(other); !errors.Is(err, other) || errors.Is(err, ErrCancelled) {
		t.Errorf("mapAbort(other) = %v, want it unchanged", err)
	}
	if err := mapAbort(nil); err != nil {
		t.Errorf("mapAbort(nil) = %v", err)
	}
}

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
	// Progress callbacks call SetText from another goroutine while the
	// spinner draws; the race detector checks that this is safe.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 20 {
			s.SetText(fmt.Sprintf("Downloading %d MB", i))
			time.Sleep(10 * time.Millisecond)
		}
	}()
	<-done
	time.Sleep(150 * time.Millisecond)
	s.Stop()
	s.Stop()
	out := buf.String()
	if !strings.Contains(out, "Downloading 19 MB") || !strings.HasSuffix(out, "\x1b[?25h") {
		t.Errorf("unexpected spinner output %q", out)
	}
}

func TestHumanSize(t *testing.T) {
	for in, want := range map[int64]string{0: "0.00 B", 1024: "1024.00 B", 1536: "1.50 KB", 5 << 30: "5.00 GB"} {
		if got := HumanSize(in); got != want {
			t.Errorf("HumanSize(%d) = %s, want %s", in, got, want)
		}
	}
}
