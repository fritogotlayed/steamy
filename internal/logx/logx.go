// Package logx is a tiny logger matching the original CLI's behaviour: info
// goes to stdout, debug (only with --verbose) and errors go to stderr.
package logx

import (
	"fmt"
	"io"
)

// Logger writes user-facing output. The zero value discards everything, which
// is handy in tests.
type Logger struct {
	Out     io.Writer
	Err     io.Writer
	Verbose bool
}

// New returns a Logger writing to out and errOut.
func New(out, errOut io.Writer, verbose bool) *Logger {
	return &Logger{Out: out, Err: errOut, Verbose: verbose}
}

// Info prints a line to standard output.
func (l *Logger) Info(format string, args ...any) { l.write(l.Out, format, args...) }

// Error prints a line to standard error.
func (l *Logger) Error(format string, args ...any) { l.write(l.Err, format, args...) }

// Debug prints a line to standard error when verbose output is on.
func (l *Logger) Debug(format string, args ...any) {
	if l.Verbose {
		l.write(l.Err, format, args...)
	}
}

func (l *Logger) write(w io.Writer, format string, args ...any) {
	if l == nil || w == nil {
		return
	}
	_, _ = fmt.Fprintf(w, format+"\n", args...)
}
