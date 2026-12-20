package logx

import (
	"bytes"
	"testing"
)

func TestLogger(t *testing.T) {
	var out, errOut bytes.Buffer
	l := New(&out, &errOut, false)
	l.Info("hello %s", "there")
	l.Debug("hidden")
	l.Error("oops %d", 1)
	if got := out.String(); got != "hello there\n" {
		t.Errorf("stdout = %q", got)
	}
	if got := errOut.String(); got != "oops 1\n" {
		t.Errorf("stderr = %q, want only the error (debug is off)", got)
	}

	errOut.Reset()
	New(&out, &errOut, true).Debug("shown %d", 2)
	if got := errOut.String(); got != "shown 2\n" {
		t.Errorf("verbose debug on stderr = %q", got)
	}
}

func TestZeroLoggerDiscards(_ *testing.T) {
	var zero Logger
	zero.Info("x") // must not panic
	zero.Error("x")
	zero.Debug("x")
}
