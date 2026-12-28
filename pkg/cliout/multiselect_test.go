package cliout

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestMultiSelect(t *testing.T) {
	// huh replaces the menu with a numbered prompt when TERM is dumb.
	t.Setenv("TERM", "xterm-256color")
	tests := []struct {
		name string
		keys string
		want []int
		err  error
	}{
		{name: "nothing is preselected", keys: "\r"},
		{name: "picks are answered in option order", keys: "jjxkkx\r", want: []int{0, 2}},
		{name: "ctrl-c cancels, whatever was picked", keys: "x\x03", err: ErrCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MultiSelect(t.Context(), strings.NewReader(tt.keys), &bytes.Buffer{}, "Pick", []string{"bat", "fzf", "ripgrep"})
			if !errors.Is(err, tt.err) {
				t.Fatalf("error = %v, want %v", err, tt.err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("selected = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("a cancelled context is reported as such", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := MultiSelect(ctx, strings.NewReader(""), &bytes.Buffer{}, "Pick", []string{"bat"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})
}
