// Package ui holds terminal helpers: a spinner, table rendering and prompts.
package ui

import (
	"fmt"
	"io"
	"sync"
	"time"
)

var frames = []string{`\`, "|", "/", "-"}

// Spinner draws a one-line spinner until stopped. On a non-terminal writer it
// draws nothing, like the original.
//
// The spinner runs in its own goroutine (a lightweight thread). The mutex
// guards the fields both goroutines touch, and the done channel tells the
// drawing goroutine to exit.
type Spinner struct {
	w       io.Writer
	mu      sync.Mutex
	text    string
	active  bool
	done    chan struct{}
	stopped sync.WaitGroup
}

// StartSpinner starts a spinner on w. Pass isTerminal=false to disable drawing.
func StartSpinner(w io.Writer, isTerminal bool, text string) *Spinner {
	s := &Spinner{w: w, text: text, active: isTerminal, done: make(chan struct{})}
	if !isTerminal {
		return s
	}
	_, _ = fmt.Fprint(w, "\x1b[?25l") // hide cursor
	s.stopped.Add(1)
	go s.run()
	return s
}

func (s *Spinner) run() {
	defer s.stopped.Done()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for i := 0; ; i++ {
		s.mu.Lock()
		_, _ = fmt.Fprintf(s.w, "\r\x1b[2K%s %s", s.text, frames[i%len(frames)])
		s.mu.Unlock()
		// select waits on whichever channel is ready first.
		select {
		case <-s.done:
			return
		case <-ticker.C:
		}
	}
}

// SetText changes the text shown before the spinner.
func (s *Spinner) SetText(text string) {
	s.mu.Lock()
	s.text = text
	s.mu.Unlock()
}

// Stop clears the spinner line and restores the cursor. Calling it more than
// once is safe.
func (s *Spinner) Stop() {
	s.mu.Lock()
	active := s.active
	s.active = false
	s.mu.Unlock()
	if !active {
		return
	}
	close(s.done)
	s.stopped.Wait()
	_, _ = fmt.Fprint(s.w, "\r\x1b[2K\x1b[?25h")
}
