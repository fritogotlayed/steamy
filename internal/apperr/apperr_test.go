package apperr

import (
	"errors"
	"fmt"
	"testing"
)

func TestExitCode(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errors.New("plain"), 1},
		{New(Unknown, "x"), 1},
		{New(SteamNotFound, "x"), 2},
		{New(GameAmbiguous, "x"), 3},
		{New(UnsupportedOS, "x"), 4},
		{New(GameNotFound, "x"), 5},
		{New(ExternalDependency, "x"), 6},
		// Found even when wrapped by another error.
		{fmt.Errorf("context: %w", New(GameNotFound, "x")), 5},
	}
	for _, tt := range tests {
		if got := ExitCode(tt.err); got != tt.want {
			t.Errorf("ExitCode(%v) = %d, want %d", tt.err, got, tt.want)
		}
	}
}

func TestErrorMessageAndUnwrap(t *testing.T) {
	cause := errors.New("permission denied")
	err := New(SteamNotFound, "cannot read Steam").Wrap(cause).WithHint("check permissions")
	if err.Error() != "cannot read Steam: permission denied" {
		t.Errorf("Error() = %q", err.Error())
	}
	if !errors.Is(err, cause) {
		t.Error("errors.Is did not find the cause")
	}
	if err.Hint != "check permissions" {
		t.Errorf("Hint = %q", err.Hint)
	}
}
