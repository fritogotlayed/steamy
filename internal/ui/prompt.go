package ui

import (
	"errors"

	"github.com/charmbracelet/huh"
)

// ErrCancelled is returned when the user aborts a prompt (Ctrl+C or Esc).
var ErrCancelled = errors.New("cancelled")

// Option is one choice in a Select or MultiSelect prompt.
type Option struct {
	Label string
	Value string
}

// Prompter asks the user questions. Commands depend on this interface rather
// than on a prompt library, so tests can pass a scripted fake.
type Prompter interface {
	Select(title string, options []Option) (string, error)
	MultiSelect(title string, options []Option) ([]string, error)
	Input(title string, validate func(string) error) (string, error)
	Confirm(title string) (bool, error)
}

// Terminal is the interactive Prompter, built on charmbracelet/huh.
type Terminal struct{}

func huhOptions(options []Option) []huh.Option[string] {
	out := make([]huh.Option[string], len(options))
	for i, o := range options {
		out[i] = huh.NewOption(o.Label, o.Value)
	}
	return out
}

func mapAbort(err error) error {
	if errors.Is(err, huh.ErrUserAborted) {
		return ErrCancelled
	}
	return err
}

// Select asks for one option and returns its value.
func (Terminal) Select(title string, options []Option) (string, error) {
	var v string
	err := huh.NewSelect[string]().Title(title).Options(huhOptions(options)...).Value(&v).Run()
	return v, mapAbort(err)
}

// MultiSelect asks for any number of options and returns their values.
func (Terminal) MultiSelect(title string, options []Option) ([]string, error) {
	var v []string
	err := huh.NewMultiSelect[string]().Title(title).Options(huhOptions(options)...).Value(&v).Run()
	return v, mapAbort(err)
}

// Input asks for a line of text.
func (Terminal) Input(title string, validate func(string) error) (string, error) {
	var v string
	in := huh.NewInput().Title(title).Value(&v)
	if validate != nil {
		in = in.Validate(validate)
	}
	return v, mapAbort(in.Run())
}

// Confirm asks a yes/no question.
func (Terminal) Confirm(title string) (bool, error) {
	var v bool
	err := huh.NewConfirm().Title(title).Value(&v).Run()
	return v, mapAbort(err)
}
