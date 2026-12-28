package cliout

import (
	"context"
	"errors"
	"fmt"
	"io"

	"charm.land/huh/v2"
)

// ErrCancelled is returned by a prompt the user left without answering.
var ErrCancelled = errors.New("cancelled")

// MultiSelect draws a filterable menu of options on out, none of them selected, and
// returns the indexes of the ones the user picked, in the order of options. Leaving the
// menu with Ctrl-C answers ErrCancelled. Callers decide whether in and out can be
// prompted at all (see IsTerminal).
func MultiSelect(ctx context.Context, in io.Reader, out io.Writer, title string, options []string) ([]int, error) {
	choices := make([]huh.Option[int], len(options))
	for i, option := range options {
		choices[i] = huh.NewOption(option, i)
	}
	var selected []int
	menu := huh.NewMultiSelect[int]().
		Title(title).
		Description("space toggle • / filter • enter confirm • ctrl+c cancel").
		Options(choices...).
		Filterable(true).
		Value(&selected)
	// huh's own help footer makes a list longer than the terminal one line too tall, which
	// cuts off the title and the filter being typed; the description names the keys instead.
	// Base16 draws with the terminal's own palette, as the logger does.
	err := huh.NewForm(huh.NewGroup(menu)).
		WithShowHelp(false).
		WithTheme(huh.ThemeFunc(huh.ThemeBase16)).
		WithInput(in).
		WithOutput(out).
		RunWithContext(ctx)
	// huh reports a cancelled context as a timeout.
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, huh.ErrUserAborted) {
		return nil, ErrCancelled
	}
	if err != nil {
		return nil, fmt.Errorf("showing menu: %w", err)
	}
	return selected, nil
}
