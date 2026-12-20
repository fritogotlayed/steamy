// Package apperr defines the user-facing error type steamy returns from its
// commands, and maps it to process exit codes.
//
// Go has no exceptions: functions return an error value as their last result.
// Wrapping a lower-level error (fmt.Errorf("...: %w", err)) keeps the cause, and
// errors.As lets main find our *Error anywhere in that chain.
package apperr

import "errors"

// Code classifies an error. The exit codes match the original CLI so scripts
// written against it keep working.
type Code int

// Error codes. Each maps to an exit code in ExitCode.
const (
	Unknown Code = iota
	SteamNotFound
	GameAmbiguous
	UnsupportedOS
	GameNotFound
	ExternalDependency
)

// Error is a failure the user can act on: a message plus an optional hint.
type Error struct {
	Code    Code
	Message string
	Hint    string
	Err     error // optional underlying cause
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap exposes the cause to errors.Is and errors.As.
func (e *Error) Unwrap() error { return e.Err }

// New builds an *Error. Use WithHint and Wrap to add detail.
func New(code Code, msg string) *Error { return &Error{Code: code, Message: msg} }

// WithHint returns e with a hint attached.
func (e *Error) WithHint(hint string) *Error { e.Hint = hint; return e }

// Wrap returns e with an underlying cause attached.
func (e *Error) Wrap(err error) *Error { e.Err = err; return e }

// ExitCode returns the process exit code for err: 0 for nil, the mapped code
// for an *Error, and 1 for anything else.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var e *Error
	if !errors.As(err, &e) {
		return 1
	}
	switch e.Code {
	case SteamNotFound:
		return 2
	case GameAmbiguous:
		return 3
	case UnsupportedOS:
		return 4
	case GameNotFound:
		return 5
	case ExternalDependency:
		return 6
	default:
		return 1
	}
}
