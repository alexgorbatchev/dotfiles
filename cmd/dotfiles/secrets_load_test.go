package main

import "testing"

func TestSecretsLoad_DirectInvocationExplainsWrapper(t *testing.T) {
	_, err := runCommand("secrets", "load")
	if err == nil {
		t.Fatal("expected error when calling secrets load directly outside shell wrapper")
	}
	mustContain(t, "error", err.Error(), "secrets env", `dotfiles secrets load`)

	if _, err := runCommand("secrets", "load", "extra"); err == nil {
		t.Fatal("secrets load accepted positional argument")
	}
}
