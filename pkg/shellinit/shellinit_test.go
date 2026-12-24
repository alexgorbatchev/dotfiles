package shellinit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/shell"
)

func TestInjector_Inject(t *testing.T) {
	tests := []struct {
		name        string
		setupFS     func() fs.FS
		opts        InjectOptions
		wantUpdated bool
		wantContent string
		wantPerm    os.FileMode
		wantErr     bool
	}{
		{
			name: "inject into existing empty file",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				_ = mem.WriteFile("/home/user/.bashrc", []byte(""), 0644)
				return mem
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.bashrc",
				Shell:       "bash",
				ScriptPath:  "/home/user/.dotfiles/init.sh",
			},
			wantUpdated: true,
			wantContent: "# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource /home/user/.dotfiles/init.sh\n# End of dotfiles initialization\n",
			wantPerm:    0644,
		},
		{
			name: "inject into file with existing content",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				_ = mem.WriteFile("/home/user/.zshrc", []byte("export FOO=bar\n"), 0644)
				return mem
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.zshrc",
				Shell:       "zsh",
				ScriptPath:  "/home/user/.dotfiles/init.sh",
			},
			wantUpdated: true,
			wantContent: "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource /home/user/.dotfiles/init.sh\n# End of dotfiles initialization\n",
			wantPerm:    0644,
		},
		{
			name: "update existing block in file",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				existing := "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/old_init.sh\"\nsome other setting\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0644)
				return mem
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.zshrc",
				Shell:       "zsh",
				ScriptPath:  "/home/user/.dotfiles/new_init.sh",
			},
			wantUpdated: true,
			wantContent: "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource /home/user/.dotfiles/new_init.sh\n# End of dotfiles initialization\nsome other setting\n",
			wantPerm:    0644,
		},
		{
			name: "update existing block in read-only file",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				existing := "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/old_init.sh\"\nsome other setting\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0444)
				return mem
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.zshrc",
				Shell:       "zsh",
				ScriptPath:  "/home/user/.dotfiles/new_init.sh",
			},
			wantUpdated: true,
			wantContent: "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource /home/user/.dotfiles/new_init.sh\n# End of dotfiles initialization\nsome other setting\n",
			wantPerm:    0444,
		},
		{
			name: "no update needed if block matches exactly",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				existing := "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource /home/user/.dotfiles/init.sh\n# End of dotfiles initialization\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0644)
				return mem
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.zshrc",
				Shell:       "zsh",
				ScriptPath:  "/home/user/.dotfiles/init.sh",
			},
			wantUpdated: false,
			wantContent: "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource /home/user/.dotfiles/init.sh\n# End of dotfiles initialization\n",
			wantPerm:    0644,
		},
		{
			name: "no update needed if raw source pattern exists elsewhere",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				existing := "export FOO=bar\nsource \"/home/user/.dotfiles/init.sh\"\nsome setting\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0644)
				return mem
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.zshrc",
				Shell:       "zsh",
				ScriptPath:  "/home/user/.dotfiles/init.sh",
			},
			wantUpdated: false,
			wantContent: "export FOO=bar\nsource \"/home/user/.dotfiles/init.sh\"\nsome setting\n",
			wantPerm:    0644,
		},
		{
			name: "empty profile path causes error",
			setupFS: func() fs.FS {
				return fs.NewMemFS()
			},
			opts: InjectOptions{
				ProfilePath: "",
				Shell:       "zsh",
				ScriptPath:  "/home/user/.dotfiles/init.sh",
			},
			wantUpdated: false,
			wantErr:     true,
		},
		{
			name: "empty script path causes error",
			setupFS: func() fs.FS {
				return fs.NewMemFS()
			},
			opts: InjectOptions{
				ProfilePath: "/home/user/.zshrc",
				Shell:       "zsh",
				ScriptPath:  "",
			},
			wantUpdated: false,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			memFS := tt.setupFS()
			inj := NewInjector(memFS)
			gotUpdated, err := inj.Inject(tt.opts)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Inject() error = %v, wantErr %v", err, tt.wantErr)
			}
			if gotUpdated != tt.wantUpdated {
				t.Errorf("Inject() wasUpdated = %v, want %v", gotUpdated, tt.wantUpdated)
			}

			if !tt.wantErr {
				bytes, err := memFS.ReadFile(tt.opts.ProfilePath)
				if err != nil {
					t.Fatalf("Failed to read profile file: %v", err)
				}
				gotContent := string(bytes)
				if gotContent != tt.wantContent {
					t.Errorf("Inject() file content =\n%q\nwant =\n%q", gotContent, tt.wantContent)
				}

				if tt.wantPerm != 0 {
					info, err := memFS.Stat(tt.opts.ProfilePath)
					if err != nil {
						t.Fatalf("Failed to stat profile file: %v", err)
					}
					if info.Mode().Perm() != tt.wantPerm {
						t.Errorf("Inject() file perm = %#o, want %#o", info.Mode().Perm(), tt.wantPerm)
					}
				}
			}
		})
	}
}

// TestInjector_Inject_MissingProfile pins v1's onlyIfExists behaviour: a profile that
// does not exist is reported, never created, so the user keeps ownership of the file.
func TestInjector_Inject_MissingProfile(t *testing.T) {
	memFS := fs.NewMemFS()
	_ = memFS.MkdirAll("/home/user", 0755)
	inj := NewInjector(memFS)

	updated, err := inj.Inject(InjectOptions{
		ProfilePath: "/home/user/.zshrc",
		Shell:       "zsh",
		ScriptPath:  "/home/user/.dotfiles/init.sh",
	})
	if !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("Inject() error = %v, want ErrProfileNotFound", err)
	}
	if !strings.Contains(err.Error(), "/home/user/.zshrc") {
		t.Errorf("Inject() error %q does not name the profile", err)
	}
	if updated {
		t.Error("Inject() reported an update for a missing profile")
	}
	exists, statErr := memFS.Exists("/home/user/.zshrc")
	if statErr != nil {
		t.Fatalf("checking profile: %v", statErr)
	}
	if exists {
		t.Error("Inject() created the missing profile; it must leave it to the user")
	}
}

func TestInjector_Remove(t *testing.T) {
	tests := []struct {
		name        string
		setupFS     func() fs.FS
		profilePath string
		wantUpdated bool
		wantContent string
		wantErr     bool
	}{
		{
			name: "remove existing block",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				content := "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/init.sh\"\nsome other setting\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(content), 0644)
				return mem
			},
			profilePath: "/home/user/.zshrc",
			wantUpdated: true,
			wantContent: "export FOO=bar\n\nsome other setting\n",
		},
		{
			name: "remove existing block from read-only file",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				content := "export FOO=bar\n\n# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/init.sh\"\nsome other setting\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(content), 0444)
				return mem
			},
			profilePath: "/home/user/.zshrc",
			wantUpdated: true,
			wantContent: "export FOO=bar\n\nsome other setting\n",
		},
		{
			name: "no block present",
			setupFS: func() fs.FS {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				content := "export FOO=bar\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(content), 0644)
				return mem
			},
			profilePath: "/home/user/.zshrc",
			wantUpdated: false,
			wantContent: "export FOO=bar\n",
		},
		{
			name: "file does not exist",
			setupFS: func() fs.FS {
				return fs.NewMemFS()
			},
			profilePath: "/home/user/.zshrc",
			wantUpdated: false,
			wantContent: "",
		},
		{
			name: "empty profile path error",
			setupFS: func() fs.FS {
				return fs.NewMemFS()
			},
			profilePath: "",
			wantUpdated: false,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			memFS := tt.setupFS()
			inj := NewInjector(memFS)
			gotUpdated, err := inj.Remove(tt.profilePath)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Remove() error = %v, wantErr %v", err, tt.wantErr)
			}
			if gotUpdated != tt.wantUpdated {
				t.Errorf("Remove() wasUpdated = %v, want %v", gotUpdated, tt.wantUpdated)
			}

			if !tt.wantErr && tt.profilePath != "" {
				exists, _ := memFS.Exists(tt.profilePath)
				if exists {
					bytes, err := memFS.ReadFile(tt.profilePath)
					if err != nil {
						t.Fatalf("Failed to read profile file: %v", err)
					}
					gotContent := string(bytes)
					if gotContent != tt.wantContent {
						t.Errorf("Remove() file content =\n%q\nwant =\n%q", gotContent, tt.wantContent)
					}
				}
			}
		})
	}
}

type ErroringFS struct {
	fs.FS
	errOnExists    bool
	errOnReadFile  bool
	errOnWriteFile bool
	// failChmodPerm makes Chmod fail when asked for exactly this mode, which
	// distinguishes the unlock (0644) from the relock (original mode) of a read-only
	// profile. Zero disables the failure.
	failChmodPerm os.FileMode
}

func (e *ErroringFS) Chmod(path string, perm os.FileMode) error {
	if e.failChmodPerm != 0 && perm == e.failChmodPerm {
		return javaError("chmod error")
	}
	return e.FS.Chmod(path, perm)
}

func (e *ErroringFS) Exists(path string) (bool, error) {
	if e.errOnExists {
		return false, javaError("exists error")
	}
	return e.FS.Exists(path)
}

func (e *ErroringFS) ReadFile(path string) ([]byte, error) {
	if e.errOnReadFile {
		return nil, javaError("readfile error")
	}
	return e.FS.ReadFile(path)
}

func (e *ErroringFS) WriteFile(path string, data []byte, perm os.FileMode) error {
	if e.errOnWriteFile {
		return javaError("writefile error")
	}
	return e.FS.WriteFile(path, data, perm)
}

func javaError(msg string) error {
	return fmt.Errorf("mock %s", msg)
}

func TestInjector_Errors(t *testing.T) {
	baseMem := fs.NewMemFS()
	_ = baseMem.MkdirAll("/home/user", 0755)
	_ = baseMem.WriteFile("/home/user/.zshrc", []byte("export FOO=bar\n"), 0644)

	t.Run("exists error in Inject", func(t *testing.T) {
		errFS := &ErroringFS{FS: baseMem, errOnExists: true}
		inj := NewInjector(errFS)
		_, err := inj.Inject(InjectOptions{
			ProfilePath: "/home/user/.zshrc",
			Shell:       "zsh",
			ScriptPath:  "/home/user/.dotfiles/init.sh",
		})
		if err == nil {
			t.Fatal("expected error on Exists")
		}
	})

	t.Run("read error in Inject", func(t *testing.T) {
		errFS := &ErroringFS{FS: baseMem, errOnReadFile: true}
		inj := NewInjector(errFS)
		_, err := inj.Inject(InjectOptions{
			ProfilePath: "/home/user/.zshrc",
			Shell:       "zsh",
			ScriptPath:  "/home/user/.dotfiles/init.sh",
		})
		if err == nil {
			t.Fatal("expected error on ReadFile")
		}
	})

	t.Run("write error in Inject - existing block update", func(t *testing.T) {
		mem := fs.NewMemFS()
		_ = mem.MkdirAll("/home/user", 0755)
		existing := "# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/old.sh\"\n"
		_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0644)

		errFS := &ErroringFS{FS: mem, errOnWriteFile: true}
		inj := NewInjector(errFS)
		_, err := inj.Inject(InjectOptions{
			ProfilePath: "/home/user/.zshrc",
			Shell:       "zsh",
			ScriptPath:  "/home/user/.dotfiles/new.sh",
		})
		if err == nil {
			t.Fatal("expected error on WriteFile")
		}
	})

	t.Run("write error in Inject - appending block", func(t *testing.T) {
		mem := fs.NewMemFS()
		_ = mem.MkdirAll("/home/user", 0755)
		_ = mem.WriteFile("/home/user/.zshrc", []byte("export FOO=bar\n"), 0644)
		errFS := &ErroringFS{FS: mem, errOnWriteFile: true}
		inj := NewInjector(errFS)
		_, err := inj.Inject(InjectOptions{
			ProfilePath: "/home/user/.zshrc",
			Shell:       "zsh",
			ScriptPath:  "/home/user/.dotfiles/new.sh",
		})
		if err == nil {
			t.Fatal("expected error on WriteFile")
		}
	})

	t.Run("chmod errors on a read-only profile are reported", func(t *testing.T) {
		tests := []struct {
			name          string
			failChmodPerm os.FileMode
			wantMessage   string
		}{
			{"unlock fails", 0644, "unlocking read-only profile"},
			{"relock fails", 0444, "restoring profile permissions"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				mem := fs.NewMemFS()
				_ = mem.MkdirAll("/home/user", 0755)
				existing := "# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/old.sh\"\n"
				_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0444)

				inj := NewInjector(&ErroringFS{FS: mem, failChmodPerm: tt.failChmodPerm})
				_, err := inj.Inject(InjectOptions{
					ProfilePath: "/home/user/.zshrc",
					Shell:       "zsh",
					ScriptPath:  "/home/user/.dotfiles/new.sh",
				})
				if err == nil || !strings.Contains(err.Error(), tt.wantMessage) {
					t.Fatalf("Inject() error = %v, want it to mention %q", err, tt.wantMessage)
				}
			})
		}
	})

	t.Run("exists error in Remove", func(t *testing.T) {
		errFS := &ErroringFS{FS: baseMem, errOnExists: true}
		inj := NewInjector(errFS)
		_, err := inj.Remove("/home/user/.zshrc")
		if err == nil {
			t.Fatal("expected error on Exists")
		}
	})

	t.Run("read error in Remove", func(t *testing.T) {
		errFS := &ErroringFS{FS: baseMem, errOnReadFile: true}
		inj := NewInjector(errFS)
		_, err := inj.Remove("/home/user/.zshrc")
		if err == nil {
			t.Fatal("expected error on ReadFile")
		}
	})

	t.Run("write error in Remove", func(t *testing.T) {
		mem := fs.NewMemFS()
		_ = mem.MkdirAll("/home/user", 0755)
		existing := "# Generated via dotfiles generator - do not modify\n# ------------------------------------------------------------------------------\nsource \"/home/user/.dotfiles/old.sh\"\n"
		_ = mem.WriteFile("/home/user/.zshrc", []byte(existing), 0644)

		errFS := &ErroringFS{FS: mem, errOnWriteFile: true}
		inj := NewInjector(errFS)
		_, err := inj.Remove("/home/user/.zshrc")
		if err == nil {
			t.Fatal("expected error on WriteFile")
		}
	})
}

// The bash/zsh form runs in the shell itself: what matters is the PATH it leaves.
func TestFormatPathPlacesTheDirectoryFirstInBashAndZsh(t *testing.T) {
	const dir = "/home/user/my bin"
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "absent", path: "/usr/bin:/bin", want: dir + ":/usr/bin:/bin"},
		// path_helper moved the system directories ahead of it in a macOS login shell.
		{name: "present behind other directories", path: "/opt/homebrew/bin:/usr/bin:" + dir + ":/bin", want: dir + ":/opt/homebrew/bin:/usr/bin:/bin"},
		{name: "already first", path: dir + ":/usr/bin", want: dir + ":/usr/bin"},
		{name: "present more than once", path: "/usr/bin:" + dir + ":" + dir + ":/bin:" + dir, want: dir + ":/usr/bin:/bin"},
		{name: "last", path: "/usr/bin:" + dir, want: dir + ":/usr/bin"},
		{name: "only entry", path: dir, want: dir},
		// A trailing colon would put the current directory on PATH.
		{name: "empty", path: "", want: dir},
		{name: "a directory sharing its prefix stays", path: "/usr/bin:" + dir + "2", want: dir + ":/usr/bin:" + dir + "2"},
	}
	shells := []struct {
		name string
		args []string
	}{
		{name: "bash", args: []string{"--noprofile", "--norc", "-c"}},
		{name: "zsh", args: []string{"-f", "-c"}},
	}
	for _, sh := range shells {
		shellPath, err := lookShellBinary(sh.name)
		if err != nil {
			t.Logf("%s is not on PATH as a binary; skipping its cases: %v", sh.name, err)
			continue
		}
		for _, tt := range tests {
			t.Run(sh.name+"/"+tt.name, func(t *testing.T) {
				// Even zsh -f reads the system zshenv, which may replace an empty
				// PATH. Set the fixture after startup through a positional argument.
				// Sourcing twice mirrors nested shells: the second run must leave PATH as the first did.
				script := "PATH=\"$1\"\n" + FormatPath(sh.name, dir) + "\n" + FormatPath(sh.name, dir) + "\nprintf '%s' \"$PATH\""
				// A script that never ends would hang every shell start: fail instead of waiting.
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				cmd := osexec.CommandContext(ctx, shellPath, append(sh.args, script, "dotfiles-path-test", tt.path)...)
				cmd.Env = []string{"PATH=" + tt.path}
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s -c failed: %v\n%s", sh.name, err, out)
				}
				if got := string(out); got != tt.want {
					t.Errorf("PATH = %q, want %q", got, tt.want)
				}
			})
		}
	}
}

// lookShellBinary finds the shell itself on PATH, passing over wrapper scripts such as
// dotfiles shims: the cases run it with PATH replaced, where a wrapper's own interpreter
// (`#!/usr/bin/env bash`) cannot be found.
func lookShellBinary(name string) (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate, err := osexec.LookPath(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		f, err := os.Open(candidate)
		if err != nil {
			continue
		}
		magic := make([]byte, 2)
		_, readErr := io.ReadFull(f, magic)
		_ = f.Close()
		if readErr == nil && string(magic) != "#!" {
			return candidate, nil
		}
	}
	return "", osexec.ErrNotFound
}

func TestFormatPath(t *testing.T) {
	tests := []struct {
		name      string
		shell     string
		targetDir string
		want      string
	}{
		{
			name:      "powershell path append",
			shell:     "powershell",
			targetDir: "/home/user/bin",
			want: `$filtered = ($env:PATH -split [IO.Path]::PathSeparator | Where-Object { $_ -and $_ -ne '/home/user/bin' }) -join [IO.Path]::PathSeparator
$env:PATH = if ($filtered) { '/home/user/bin' + [IO.Path]::PathSeparator + $filtered } else { '/home/user/bin' }`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatPath(tt.shell, tt.targetDir)
			if got != tt.want {
				t.Errorf("FormatPath(%q, %q) =\n%q\nwant =\n%q", tt.shell, tt.targetDir, got, tt.want)
			}
		})
	}
}

func TestFormatFpath(t *testing.T) {
	completionsDir := "/home/user/.generated/shell-scripts/zsh/completions"
	want := "typeset -U fpath\nfpath=(/home/user/.generated/shell-scripts/zsh/completions $fpath)"
	got := FormatFpath(completionsDir)
	if got != want {
		t.Errorf("FormatFpath(%q) =\n%q\nwant =\n%q", completionsDir, got, want)
	}
}

func TestFormatCompletionLoad(t *testing.T) {
	const dir = "/home/user/.generated/shell-scripts/bash/completions"
	tests := []struct {
		name  string
		shell string
		want  string
	}{
		{
			name:  "zsh puts the directory on fpath",
			shell: "zsh",
			want:  FormatFpath(dir),
		},
		{
			name:  "bash sources every file in the current shell",
			shell: "bash",
			want: `__dotfiles_completion_nullglob="$(shopt -p nullglob)"
shopt -s nullglob
for completion_script in /home/user/.generated/shell-scripts/bash/completions/*; do
  [[ -f "$completion_script" ]] && source "$completion_script"
done
eval "$__dotfiles_completion_nullglob"
unset __dotfiles_completion_nullglob`,
		},
		{
			name:  "powershell dot-sources every script",
			shell: "powershell",
			want: `if (Test-Path -LiteralPath '/home/user/.generated/shell-scripts/bash/completions') {
  Get-ChildItem -LiteralPath '/home/user/.generated/shell-scripts/bash/completions' -Filter "*.ps1" | ForEach-Object { . $_.FullName }
}`,
		},
		{
			name:  "unsupported shell",
			shell: "fish",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatCompletionLoad(tt.shell, dir)
			if got != tt.want {
				t.Errorf("FormatCompletionLoad(%q, %q) =\n%q\nwant =\n%q", tt.shell, dir, got, tt.want)
			}
		})
	}
}

func TestFormatOnceLoop(t *testing.T) {
	tests := []struct {
		name    string
		shell   string
		onceDir string
		want    string
	}{
		{
			name:    "zsh once loop",
			shell:   "zsh",
			onceDir: "/home/user/.once",
			want: `for once_script in /home/user/.once/*.zsh(N); do
  [[ -f "$once_script" ]] && source "$once_script"
done`,
		},
		{
			name:    "bash once loop runs in the current shell",
			shell:   "bash",
			onceDir: "/home/user/.once",
			want: `__dotfiles_nullglob="$(shopt -p nullglob)"
shopt -s nullglob
for once_script in /home/user/.once/*.sh; do
  [[ -f "$once_script" ]] && source "$once_script"
done
eval "$__dotfiles_nullglob"
unset __dotfiles_nullglob`,
		},
		{
			name:    "powershell once loop",
			shell:   "powershell",
			onceDir: "/home/user/.once",
			want: `if (Test-Path -LiteralPath '/home/user/.once') {
  Get-ChildItem -LiteralPath '/home/user/.once' -Filter "*.ps1" | ForEach-Object { & $_.FullName }
}`,
		},
		{
			name:    "unsupported shell",
			shell:   "fish",
			onceDir: "/home/user/.once",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatOnceLoop(tt.shell, tt.onceDir)
			if got != tt.want {
				t.Errorf("FormatOnceLoop(%q, %q) =\n%q\nwant =\n%q", tt.shell, tt.onceDir, got, tt.want)
			}
		})
	}
}

func TestHeaderFormatting(t *testing.T) {
	t.Run("HeaderLine centered title", func(t *testing.T) {
		got := HeaderLine("=", "Dotfiles CLI")
		expected := "# ================================ Dotfiles CLI ================================="
		if got != expected {
			t.Errorf("HeaderLine() = %q, want %q", got, expected)
		}
	})

	t.Run("GenerateFileHeader", func(t *testing.T) {
		got := GenerateFileHeader("/home/user/.dotfiles")
		if !strings.Contains(got, "THIS FILE IS AUTOMATICALLY GENERATED BY THE DOTFILES MANAGEMENT TOOL") {
			t.Errorf("expected header to contain warning text, got:\n%s", got)
		}
		if !strings.Contains(got, "# Dotfiles directory: /home/user/.dotfiles") {
			t.Errorf("expected header to contain dotfiles directory, got:\n%s", got)
		}
	})

	t.Run("GenerateEndOfFile", func(t *testing.T) {
		got := GenerateEndOfFile()
		expected := "# ============================ End of Generated File ============================"
		if got != expected {
			t.Errorf("GenerateEndOfFile() = %q, want %q", got, expected)
		}
	})

	t.Run("GenerateToolHeader", func(t *testing.T) {
		gotWithConfig := GenerateToolHeader("/path/to/bat.tool.ts")
		if !strings.Contains(gotWithConfig, "# /path/to/bat.tool.ts") {
			t.Errorf("expected GenerateToolHeader to contain config path, got:\n%s", gotWithConfig)
		}

		gotEmpty := GenerateToolHeader("")
		if strings.Contains(gotEmpty, "# /") {
			t.Errorf("expected GenerateToolHeader without config path to omit file path comment, got:\n%s", gotEmpty)
		}
	})
}

func TestInitializationPreservesLiteralPathsInRealShells(t *testing.T) {
	for _, sh := range []struct {
		name, command, extension string
		args                     []string
	}{
		{"bash", "bash", ".sh", []string{"--noprofile", "--norc"}},
		{"zsh", "zsh", ".zsh", []string{"-f"}},
		{"powershell", "pwsh", ".ps1", []string{"-NoLogo", "-NoProfile", "-File"}},
	} {
		t.Run(sh.name, func(t *testing.T) {
			executable, err := osexec.LookPath(sh.command)
			if err != nil {
				t.Skipf("%s is unavailable: %v", sh.command, err)
			}
			for _, special := range []string{"two words", "$cash", "`tick`", `double"quote`, "single'quote", `back\slash`, "new\nline", "nonbreaking\u00a0space", "[brackets]"} {
				t.Run(special, func(t *testing.T) {
					fixtureRoot := t.TempDir()
					root := filepath.Join(fixtureRoot, special)
					// PowerShell's filesystem provider interprets backslashes as
					// separators on every host. Exercise literal PATH here while
					// keeping files it must open within its supported namespace.
					if sh.name == "powershell" && special == `back\slash` {
						root = fixtureRoot
					}
					completionDir := filepath.Join(root, "completions")
					onceDir := filepath.Join(root, "once")
					targetDir := filepath.Join(fixtureRoot, special, "bin")
					for _, dir := range []string{completionDir, onceDir, targetDir} {
						if err := os.MkdirAll(dir, 0755); err != nil {
							t.Fatal(err)
						}
					}
					completion := "COMPLETION_LOADED=yes\n"
					once := "ONCE_LOADED=yes\n"
					verify := "[[ $COMPLETION_LOADED == yes && $ONCE_LOADED == yes ]] || exit 31\nprintf '%s' \"$PATH\"\n"
					if sh.name == "zsh" {
						// Zsh loads completion functions lazily from fpath.
						verify = "[[ $fpath[1] == " + shell.Quote(completionDir) + " && $ONCE_LOADED == yes ]] || exit 32\nprintf '%s' \"$PATH\"\n"
					}
					if sh.name == "powershell" {
						completion = "$env:COMPLETION_LOADED = 'yes'\n"
						once = "$env:ONCE_LOADED = 'yes'\n"
						verify = "if ($env:COMPLETION_LOADED -ne 'yes' -or $env:ONCE_LOADED -ne 'yes') { exit 33 }\n[Console]::Write($env:PATH)\n"
					}
					for name, content := range map[string]string{
						filepath.Join(completionDir, "completion"+sh.extension): completion,
						filepath.Join(onceDir, "once"+sh.extension):             once,
					} {
						if err := os.WriteFile(name, []byte(content), 0644); err != nil {
							t.Fatal(err)
						}
					}
					code := GenerateFileHeader(root) + "\n" + GenerateToolHeader(filepath.Join(root, "tool.ts")) + "\n" + FormatPath(sh.name, targetDir) + "\n" + FormatPath(sh.name, targetDir) + "\n" + FormatCompletionLoad(sh.name, completionDir) + "\n" + FormatOnceLoop(sh.name, onceDir) + "\n" + verify
					script := filepath.Join(root, "main"+sh.extension)
					if err := os.WriteFile(script, []byte(code), 0644); err != nil {
						t.Fatal(err)
					}
					profile := filepath.Join(root, "profile"+sh.extension)
					const original = "# existing profile\n"
					if err := os.WriteFile(profile, []byte(original), 0644); err != nil {
						t.Fatal(err)
					}
					inj := NewInjector(fs.NewOSFS())
					opts := InjectOptions{ProfilePath: profile, Shell: sh.name, ScriptPath: filepath.Join(root, "old"+sh.extension)}
					if updated, err := inj.Inject(opts); err != nil || !updated {
						t.Fatalf("inject old script: updated=%v err=%v", updated, err)
					}
					opts.ScriptPath = script
					if updated, err := inj.Inject(opts); err != nil || !updated {
						t.Fatalf("replace script: updated=%v err=%v", updated, err)
					}
					if updated, err := inj.Inject(opts); err != nil || updated {
						t.Fatalf("unchanged script: updated=%v err=%v", updated, err)
					}
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					cmd := osexec.CommandContext(ctx, executable, append(append([]string{}, sh.args...), profile)...)
					cmd.Env = append(os.Environ(), "COMPLETION_LOADED=", "ONCE_LOADED=")
					output, err := cmd.CombinedOutput()
					if err != nil {
						t.Fatalf("source profile: %v\n%s\nscript:\n%s", err, output, code)
					}
					if !strings.HasPrefix(string(output), targetDir+string(os.PathListSeparator)) || strings.Count(string(output), targetDir) != 1 {
						t.Errorf("PATH should start with one literal target %q, got %q", targetDir, output)
					}
					if removed, err := inj.Remove(profile); err != nil || !removed {
						t.Fatalf("remove block: removed=%v err=%v", removed, err)
					}
					remaining, err := os.ReadFile(profile)
					if err != nil || string(remaining) != original {
						t.Errorf("remove preserved profile: %q, %v", remaining, err)
					}
				})
			}
		})
	}
}

// The generated code is run in pwsh by TestGeneratedPowerShellAliasesRun in
// pkg/orchestrator. This covers how names and values are written into it.
func TestPowerShellAliasWrapper(t *testing.T) {
	tests := []struct {
		name, alias, value string
		want               []string
	}{
		{
			name:  "command line",
			alias: "ghp",
			value: "gh pr",
			want: []string{
				"function __dotfiles_alias_ghp {",
				"__dotfiles_run_alias 'ghp' 'gh pr' $args",
				"__dotfiles_set_alias 'ghp' __dotfiles_alias_ghp",
			},
		},
		{
			name:  "quoted command",
			alias: "tool",
			value: ` "C:/Program Files/tool.exe" --name 'x' `,
			want:  []string{`__dotfiles_run_alias 'tool' '& "C:/Program Files/tool.exe" --name ''x''' $args`},
		},
		{
			name:  "special characters in the name",
			alias: "g_1?.",
			value: "git status",
			want: []string{
				"function __dotfiles_alias_g_5f_1_3f__2e_ {",
				"__dotfiles_set_alias 'g_1?.' __dotfiles_alias_g_5f_1_3f__2e_",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PowerShellAliasWrapper(tt.alias, tt.value)
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("expected %q in:\n%s", want, got)
				}
			}
		})
	}
}
