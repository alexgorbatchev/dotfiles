package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/cliout"
)

// stubUpdateMenu makes the run believe it has a terminal and answers the menu with
// answer. The returned slice holds the rows of the menu, nil while it was not opened.
func stubUpdateMenu(t *testing.T, answer []int, answerErr error) *[]string {
	t.Helper()
	t.Setenv("AGENT", "")
	origTerminal, origSelect := stdioIsTerminal, selectUpdates
	t.Cleanup(func() { stdioIsTerminal, selectUpdates = origTerminal, origSelect })
	var rows []string
	stdioIsTerminal = func(io.Reader, io.Writer) bool { return true }
	selectUpdates = func(_ context.Context, _ io.Reader, _ io.Writer, _ string, options []string) ([]int, error) {
		rows = options
		return answer, answerErr
	}
	return &rows
}

func TestUpdateCommand_Interactive(t *testing.T) {
	t.Setenv("DOTFILES_E2E_USE_REAL_INSTALLERS", "true")
	const repoNewer, repoSame, repoMissing = "acme/menu-newer", "acme/menu-same", "acme/menu-missing"
	newReleaseServer(t, map[string]mockRelease{
		repoNewer: {Tag: "v9.9.9", Binaries: []string{"alpha", "longer-name", "sudo-tool"}},
		repoSame:  {Tag: "v0.1.0", Binaries: []string{"same", "ahead", "pinned"}},
	})
	tool := func(repo string) string {
		return fmt.Sprintf(`install("github-release", { repo: %q, assetPattern: %q })`, repo, releaseAssetName)
	}
	project := func(t *testing.T, tools tsTools, installed map[string]string) e2eProject {
		t.Helper()
		p := newE2EProject(t, tools)
		for name, version := range installed {
			dir := filepath.Join(p.Root, "installed", name)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatalf("creating install dir: %v", err)
			}
			p.seedInstallation(t, name, version, dir)
		}
		return p
	}
	twoUpdates := func(t *testing.T) e2eProject {
		return project(t, tsTools{"alpha": tool(repoNewer), "longer-name": tool(repoNewer)},
			map[string]string{"alpha": "v0.1.0", "longer-name": "v0.1.0"})
	}

	t.Run("offers only available updates and installs the picked one", func(t *testing.T) {
		p := project(t, tsTools{
			"alpha":           tool(repoNewer),
			"longer-name":     tool(repoNewer),
			"same":            tool(repoSame),
			"ahead":           tool(repoSame),
			"pinned":          tool(repoNewer) + `.version("v0.1.0")`,
			"hand":            `install("manual")`,
			"never-installed": tool(repoNewer),
			"off":             tool(repoNewer) + `.disable()`,
		}, map[string]string{"alpha": "v0.1.0", "longer-name": "v0.2.0", "same": "v0.1.0", "ahead": "v1.0.0", "pinned": "v0.1.0", "hand": "v1.0.0", "off": "v0.1.0"})
		rows := stubUpdateMenu(t, []int{1}, nil)

		// The root alias shares the command and must share its flags.
		out, err := p.run("update", "-i")
		if err != nil {
			t.Fatalf("update -i: %v\n%s", err, out.Combined)
		}
		want := []string{
			"alpha        v0.1.0 -> v9.9.9  github-release",
			"longer-name  v0.2.0 -> v9.9.9  github-release",
		}
		if !slices.Equal(*rows, want) {
			t.Fatalf("menu = %q, want %q", *rows, want)
		}
		mustContain(t, "stderr", out.Stderr, "[longer-name] Successfully updated to version v9.9.9")
		mustNotContain(t, "stderr", out.Stderr, "[alpha] Successfully")
	})

	// A version detected without a versionRegex is everything the tool printed.
	t.Run("a multiline version keeps its row and the picks after it", func(t *testing.T) {
		p := project(t, tsTools{"alpha": tool(repoNewer), "longer-name": tool(repoNewer)},
			map[string]string{"alpha": "0.1.0\nbuilt\ttoday", "longer-name": "v0.2.0"})
		rows := stubUpdateMenu(t, []int{1}, nil)
		out, err := p.run("tool", "update", "-i")
		if err != nil {
			t.Fatalf("tool update -i: %v\n%s", err, out.Combined)
		}
		want := []string{
			"alpha        0.1.0 built today -> v9.9.9  github-release",
			"longer-name  v0.2.0 -> v9.9.9             github-release",
		}
		if !slices.Equal(*rows, want) {
			t.Fatalf("menu = %q, want %q", *rows, want)
		}
		mustContain(t, "stderr", out.Stderr, "[longer-name] Successfully updated to version v9.9.9")
		mustNotContain(t, "stderr", out.Stderr, "[alpha] Successfully")
	})

	t.Run("a failed check still opens the menu and fails the command", func(t *testing.T) {
		p := project(t, tsTools{"alpha": tool(repoNewer), "check-fails": tool(repoMissing)},
			map[string]string{"alpha": "v0.1.0", "check-fails": "v0.1.0"})
		stubUpdateMenu(t, []int{0}, nil)
		out, err := p.run("tool", "update", "--interactive")
		mustFailAfterLogging(t, err, out)
		mustContain(t, "stderr", out.Stderr, "[check-fails] Update check failed", "[alpha] Successfully updated to version v9.9.9")
	})

	t.Run("a failed reinstall does not stop the next one", func(t *testing.T) {
		p := project(t, tsTools{"a-sudo": tool(repoNewer) + `.sudo()`, "alpha": tool(repoNewer)},
			map[string]string{"a-sudo": "v0.1.0", "alpha": "v0.1.0"})
		stubUpdateMenu(t, []int{0, 1}, nil)
		out, err := p.run("tool", "update", "-i")
		mustFailAfterLogging(t, err, out)
		mustContain(t, "stderr", out.Stderr, "[a-sudo] Updating to version v9.9.9 failed", "[alpha] Successfully updated to version v9.9.9")
	})

	for _, tt := range []struct {
		name      string
		answerErr error
		want      string
	}{
		{name: "cancelling updates nothing", answerErr: cliout.ErrCancelled, want: "Update cancelled"},
		{name: "an empty selection updates nothing", want: "No tools selected"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := twoUpdates(t)
			stubUpdateMenu(t, nil, tt.answerErr)
			out, err := p.run("tool", "update", "-i")
			if err != nil {
				t.Fatalf("tool update -i: %v\n%s", err, out.Combined)
			}
			mustContain(t, "stderr", out.Stderr, tt.want)
			mustNotContain(t, "stderr", out.Stderr, "Successfully")
		})
	}

	t.Run("a menu that cannot be shown fails the command", func(t *testing.T) {
		p := twoUpdates(t)
		broken := errors.New("no such terminal")
		stubUpdateMenu(t, nil, broken)
		if out, err := p.run("tool", "update", "-i"); !errors.Is(err, broken) {
			t.Fatalf("error = %v, want %v\n%s", err, broken, out.Combined)
		}
	})

	t.Run("no menu opens when everything is current", func(t *testing.T) {
		p := project(t, tsTools{"same": tool(repoSame)}, map[string]string{"same": "v0.1.0"})
		rows := stubUpdateMenu(t, nil, nil)
		out, err := p.run("tool", "update", "-i")
		if err != nil {
			t.Fatalf("tool update -i: %v\n%s", err, out.Combined)
		}
		mustContain(t, "stderr", out.Stderr, "No updates available")
		if *rows != nil {
			t.Fatalf("menu opened with %q", *rows)
		}
	})
}

func TestUpdateCommand_InteractiveRefusals(t *testing.T) {
	p := newE2EProject(t, tsTools{"hand": `install("manual")`})
	for _, tt := range []struct {
		name     string
		terminal bool
		agent    string
		args     []string
		want     string
	}{
		{name: "no terminal", args: []string{"tool", "update", "-i"}, want: "needs an interactive terminal"},
		{name: "agent mode", terminal: true, agent: "1", args: []string{"tool", "update", "-i"}, want: "needs an interactive terminal"},
		{name: "tool names", terminal: true, args: []string{"tool", "update", "-i", "hand"}, want: "takes no tool names"},
		{name: "force", terminal: true, args: []string{"tool", "update", "-i", "--force"}, want: "[force interactive]"},
		{name: "shim mode on the root alias", terminal: true, args: []string{"update", "-i", "--shim-mode"}, want: "[interactive shim-mode]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubUpdateMenu(t, nil, nil)
			t.Setenv("AGENT", tt.agent)
			stdioIsTerminal = func(io.Reader, io.Writer) bool { return tt.terminal }
			_, err := p.run(tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
