package arch

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestGetOS(t *testing.T) {
	oldGOOS := goos
	t.Cleanup(func() { goos = oldGOOS })

	tests := []struct {
		override string
		want     string
	}{
		{"darwin", OSDarwin},
		{"linux", OSLinux},
		{"windows", OSUnknown},
		{"freebsd", OSUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.override, func(t *testing.T) {
			goos = tt.override
			if got := GetOS(); got != tt.want {
				t.Errorf("GetOS() with override %q = %q, want %q", tt.override, got, tt.want)
			}
		})
	}
}

func TestGetArch(t *testing.T) {
	oldGOARCH := goarch
	t.Cleanup(func() { goarch = oldGOARCH })

	tests := []struct {
		override string
		want     string
	}{
		{"amd64", ArchAMD64},
		{"arm64", ArchARM64},
		{"386", ArchUnknown},
		{"mips", ArchUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.override, func(t *testing.T) {
			goarch = tt.override
			if got := GetArch(); got != tt.want {
				t.Errorf("GetArch() with override %q = %q, want %q", tt.override, got, tt.want)
			}
		})
	}
}

func TestGetSystemInfo(t *testing.T) {
	sys := GetSystemInfo()
	if sys.OS == "" || sys.Arch == "" {
		t.Errorf("GetSystemInfo() returned empty OS or Arch: %+v", sys)
	}
}

func TestDetectLibc_NonLinux(t *testing.T) {
	oldGOOS := goos
	t.Cleanup(func() { goos = oldGOOS })

	goos = "darwin"
	got := DetectLibc(func(string) bool { return true })
	if got != LibcUnknown {
		t.Errorf("DetectLibc() on non-Linux returned %q, want %q", got, LibcUnknown)
	}
}

func TestFileExists(t *testing.T) {
	if FileExists("/this/file/does/not/exist/anywhere/1234") {
		t.Errorf("Expected FileExists to return false for non-existent file")
	}

	tmpDir := t.TempDir()
	filePath := tmpDir + "/test_file.txt"
	if err := os.WriteFile(filePath, []byte("test"), 0644); err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}

	if !FileExists(filePath) {
		t.Errorf("Expected FileExists to return true for existing file")
	}

	if FileExists(tmpDir) {
		t.Errorf("Expected FileExists to return false for a directory")
	}
}

func TestDetectLibc(t *testing.T) {
	oldGOOS := goos
	t.Cleanup(func() { goos = oldGOOS })
	goos = "linux"

	tests := []struct {
		name          string
		existingFiles map[string]bool
		want          string
	}{
		{
			"glibc system",
			map[string]bool{"/lib64/ld-linux-x86-64.so.2": true},
			LibcGnu,
		},
		{
			"musl system",
			map[string]bool{"/lib/ld-musl-x86_64.so.1": true},
			LibcMusl,
		},
		{
			"ambiguous system (both loaders present)",
			map[string]bool{
				"/lib64/ld-linux-x86-64.so.2": true,
				"/lib/ld-musl-x86_64.so.1":    true,
			},
			LibcUnknown,
		},
		{
			"no loaders",
			map[string]bool{},
			LibcUnknown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existsMock := func(path string) bool {
				return tt.existingFiles[path]
			}

			got := DetectLibc(existsMock)
			if got != tt.want {
				t.Errorf("DetectLibc() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCreateArchitectureRegex(t *testing.T) {
	t.Run("creates proper regex patterns from architecture patterns", func(t *testing.T) {
		patterns := ArchitecturePatterns{
			System:   []string{"darwin", "macos"},
			CPU:      []string{"arm64", "aarch64"},
			Variants: []string{"darwin"},
		}
		regex := CreateArchitectureRegex(patterns)
		if regex.SystemPattern != "(darwin|macos)" {
			t.Errorf("SystemPattern = %q, want %q", regex.SystemPattern, "(darwin|macos)")
		}
		if regex.CPUPattern != "(arm64|aarch64)" {
			t.Errorf("CPUPattern = %q, want %q", regex.CPUPattern, "(arm64|aarch64)")
		}
		if regex.VariantPattern != "(darwin)" {
			t.Errorf("VariantPattern = %q, want %q", regex.VariantPattern, "(darwin)")
		}
	})

	t.Run("handles empty pattern arrays", func(t *testing.T) {
		patterns := ArchitecturePatterns{}
		regex := CreateArchitectureRegex(patterns)
		if regex.SystemPattern != "" || regex.CPUPattern != "" || regex.VariantPattern != "" {
			t.Errorf("Expected empty patterns, got %+v", regex)
		}
	})

	t.Run("escapes special regex characters", func(t *testing.T) {
		patterns := ArchitecturePatterns{
			System:   []string{"x86-64", "pc-windows-gnu"},
			CPU:      []string{"amd64"},
			Variants: []string{"gnu"},
		}
		regex := CreateArchitectureRegex(patterns)
		if regex.SystemPattern != "(x86-64|pc-windows-gnu)" {
			t.Errorf("SystemPattern = %q", regex.SystemPattern)
		}
	})

	t.Run("escapes patterns with regex special characters", func(t *testing.T) {
		patterns := ArchitecturePatterns{
			System:   []string{"test.system", "test+system"},
			CPU:      []string{"test*cpu"},
			Variants: []string{"test(variant)"},
		}
		regex := CreateArchitectureRegex(patterns)
		if regex.SystemPattern != `(test\.system|test\+system)` {
			t.Errorf("SystemPattern = %q, want %q", regex.SystemPattern, `(test\.system|test\+system)`)
		}
		if regex.CPUPattern != `(test\*cpu)` {
			t.Errorf("CPUPattern = %q, want %q", regex.CPUPattern, `(test\*cpu)`)
		}
		if regex.VariantPattern != `(test\(variant\))` {
			t.Errorf("VariantPattern = %q, want %q", regex.VariantPattern, `(test\(variant\))`)
		}
	})
}

func TestGetArchitecturePatterns(t *testing.T) {
	t.Run("macOS ARM64", func(t *testing.T) {
		sys := SystemInfo{OS: OSDarwin, Arch: ArchARM64}
		patterns := GetArchitecturePatterns(sys)
		expectedSystem := []string{"apple", "darwin", "apple-darwin", "dmg", "mac", "macos", "mac-os", "osx", "os-x", "os64x"}
		if !reflect.DeepEqual(patterns.System, expectedSystem) {
			t.Errorf("System = %v, want %v", patterns.System, expectedSystem)
		}
		expectedCPU := []string{"arm64", "aarch64", "aarch"}
		if !reflect.DeepEqual(patterns.CPU, expectedCPU) {
			t.Errorf("CPU = %v, want %v", patterns.CPU, expectedCPU)
		}
		expectedVariants := []string{"darwin"}
		if !reflect.DeepEqual(patterns.Variants, expectedVariants) {
			t.Errorf("Variants = %v, want %v", patterns.Variants, expectedVariants)
		}
	})

	t.Run("macOS x86_64", func(t *testing.T) {
		sys := SystemInfo{OS: OSDarwin, Arch: ArchAMD64}
		patterns := GetArchitecturePatterns(sys)
		expectedCPU := []string{"amd64", "x86_64", "x64", "x86-64"}
		if !reflect.DeepEqual(patterns.CPU, expectedCPU) {
			t.Errorf("CPU = %v, want %v", patterns.CPU, expectedCPU)
		}
	})

	t.Run("Linux x86_64 glibc", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}
		patterns := GetArchitecturePatterns(sys)
		if !reflect.DeepEqual(patterns.System, []string{"linux"}) {
			t.Errorf("System = %v", patterns.System)
		}
		if !reflect.DeepEqual(patterns.Variants, []string{"gnu", "musl", "unknown-linux"}) {
			t.Errorf("Variants = %v", patterns.Variants)
		}
	})

	t.Run("Linux ARM64 musl", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchARM64, Libc: LibcMusl}
		patterns := GetArchitecturePatterns(sys)
		if !reflect.DeepEqual(patterns.Variants, []string{"musl", "gnu", "unknown-linux"}) {
			t.Errorf("Variants = %v", patterns.Variants)
		}
	})

	t.Run("Windows x64", func(t *testing.T) {
		sys := SystemInfo{OS: "windows", Arch: ArchAMD64}
		patterns := GetArchitecturePatterns(sys)
		if !reflect.DeepEqual(patterns.System, []string{"windows", "win32", "win64", "pc-windows-gnu"}) {
			t.Errorf("System = %v", patterns.System)
		}
		if !reflect.DeepEqual(patterns.Variants, []string{"mingw", "msys", "cygwin", "pc-windows"}) {
			t.Errorf("Variants = %v", patterns.Variants)
		}
	})

	t.Run("unknown platform and architecture", func(t *testing.T) {
		sys := SystemInfo{OS: "unknown", Arch: "unknown"}
		patterns := GetArchitecturePatterns(sys)
		if patterns.System != nil || patterns.CPU != nil || patterns.Variants != nil {
			t.Errorf("Expected nil slices for unknown sys, got %+v", patterns)
		}
	})
}

func TestGetArchitectureRegex(t *testing.T) {
	t.Run("macOS ARM64", func(t *testing.T) {
		sys := SystemInfo{OS: OSDarwin, Arch: ArchARM64}
		regex := GetArchitectureRegex(sys)
		if !strings.Contains(regex.SystemPattern, "apple") || !strings.Contains(regex.SystemPattern, "darwin") {
			t.Errorf("SystemPattern = %q", regex.SystemPattern)
		}
		if !strings.Contains(regex.CPUPattern, "arm64") || !strings.Contains(regex.CPUPattern, "aarch64") {
			t.Errorf("CPUPattern = %q", regex.CPUPattern)
		}
	})

	t.Run("Linux x86_64", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64}
		regex := GetArchitectureRegex(sys)
		if !strings.Contains(regex.SystemPattern, "linux") {
			t.Errorf("SystemPattern = %q", regex.SystemPattern)
		}
		if !strings.Contains(regex.CPUPattern, "amd64") || !strings.Contains(regex.CPUPattern, "x86_64") {
			t.Errorf("CPUPattern = %q", regex.CPUPattern)
		}
	})
}

func TestIsNonBinaryAsset(t *testing.T) {
	nonBinaries := []string{
		"tool-1.0.0.sha256",
		"tool-1.0.0.sha256sum",
		"tool-1.0.0.md5",
		"tool-1.0.0.md5sum",
		"tool-1.0.0.sum",
		"tool-1.0.0.asc",
		"tool-1.0.0.sig",
		"tool-1.0.0.pem",
		"tool-1.0.0.json",
		"tool-1.0.0.txt",
		"tool-1.0.0.sbom",
		"README.md",
		"LICENSE.txt",
		"shasums.txt",
		"package.deb",
		"package.rpm",
		"package.apk",
		"package.flatpak",
		"package.pkg",
		"buildable-artifact.tar.gz",
		"extension.vsix",
		"hash.b3",
		"archive.zst",
		// cargo-dist ships an axoupdater self-updater named <app>-<target>-update beside
		// every archive, for example md-tui-aarch64-apple-darwin-update.
		"md-tui-aarch64-apple-darwin-update",
		"tool-x86_64-unknown-linux-gnu-UPDATE",
	}
	for _, name := range nonBinaries {
		if !IsNonBinaryAsset(name) {
			t.Errorf("IsNonBinaryAsset(%q) = false, want true", name)
		}
	}

	binaries := []string{
		"tool-linux-amd64.tar.gz",
		"tool-darwin-arm64.zip",
		"mytool",
		"auto-update-linux-amd64.tar.gz",
		"tool-update-linux-amd64",
	}
	for _, name := range binaries {
		if IsNonBinaryAsset(name) {
			t.Errorf("IsNonBinaryAsset(%q) = true, want false", name)
		}
	}
}

// TestIsDataAsset separates files that cannot be run from runnable artifacts that merely
// lose automatic selection: an installer refuses the former after download but must still
// install the latter when a tool picks one explicitly with assetPattern.
func TestIsDataAsset(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"tool-linux-amd64.sha256", true},
		{"SHASUMS256.txt", true},
		{"tool-linux-amd64.sig", true},
		{"dist-manifest.json", true},
		{"tool-linux-amd64.deb", true},
		{"tool-macos.pkg", true},
		{"README.md", true},
		{"md-tui-aarch64-apple-darwin-update", false},
		{"caddy_2.9.1_buildable-artifact.tar.gz", false},
		{"tool-linux-amd64.tar.gz", false},
		{"tool-linux-amd64", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsDataAsset(tt.name); got != tt.want {
				t.Errorf("IsDataAsset(%q) = %v, want %v", tt.name, got, tt.want)
			}
			if !tt.want {
				return
			}
			if !IsNonBinaryAsset(tt.name) {
				t.Errorf("IsNonBinaryAsset(%q) = false, but every data asset must also be excluded from selection", tt.name)
			}
		})
	}
}

func TestMatchesArchitecture(t *testing.T) {
	macosArm64Regex := GetArchitectureRegex(SystemInfo{OS: OSDarwin, Arch: ArchARM64})
	linuxX64Regex := GetArchitectureRegex(SystemInfo{OS: OSLinux, Arch: ArchAMD64})

	t.Run("matches macOS ARM64 assets", func(t *testing.T) {
		if !MatchesArchitecture("myapp-darwin-arm64.tar.gz", macosArm64Regex) {
			t.Errorf("Expected match for myapp-darwin-arm64.tar.gz")
		}
		if !MatchesArchitecture("myapp-macos-aarch64.zip", macosArm64Regex) {
			t.Errorf("Expected match for myapp-macos-aarch64.zip")
		}
		if !MatchesArchitecture("myapp-apple-arm64.dmg", macosArm64Regex) {
			t.Errorf("Expected match for myapp-apple-arm64.dmg")
		}
	})

	t.Run("matches Linux x64 assets", func(t *testing.T) {
		if !MatchesArchitecture("myapp-linux-amd64.tar.gz", linuxX64Regex) {
			t.Errorf("Expected match for myapp-linux-amd64.tar.gz")
		}
		if !MatchesArchitecture("myapp-linux-x86_64.zip", linuxX64Regex) {
			t.Errorf("Expected match for myapp-linux-x86_64.zip")
		}
	})

	t.Run("does not match .flatpak package files", func(t *testing.T) {
		if MatchesArchitecture("goreleaser_2.15.4_linux_amd64.flatpak", linuxX64Regex) {
			t.Errorf("Should not match .flatpak file")
		}
	})

	t.Run("does not match Android-targeted Linux assets", func(t *testing.T) {
		if MatchesArchitecture("bun-linux-x64-android-baseline.zip", linuxX64Regex) {
			t.Errorf("Should not match Android targeted asset on Linux")
		}
		if MatchesArchitecture("myapp-x86_64-linux-android.tar.gz", linuxX64Regex) {
			t.Errorf("Should not match an Android target triple on Linux")
		}
	})

	t.Run("matches a tool with Android in its name", func(t *testing.T) {
		if !MatchesArchitecture("android-fleet_0.1.2_linux_amd64.tar.gz", linuxX64Regex) {
			t.Errorf("Expected match for android-fleet_0.1.2_linux_amd64.tar.gz")
		}
	})

	t.Run("does not match wrong system or wrong cpu", func(t *testing.T) {
		if MatchesArchitecture("myapp-windows-arm64.zip", macosArm64Regex) {
			t.Errorf("Should not match wrong OS")
		}
		if MatchesArchitecture("myapp-darwin-x86_64.tar.gz", macosArm64Regex) {
			t.Errorf("Should not match wrong CPU")
		}
	})

	t.Run("case insensitive", func(t *testing.T) {
		if !MatchesArchitecture("MyApp-Darwin-ARM64.tar.gz", macosArm64Regex) {
			t.Errorf("Case insensitive match failed")
		}
	})

	t.Run("empty patterns match all binary assets", func(t *testing.T) {
		emptyRegex := ArchitectureRegex{}
		if !MatchesArchitecture("any-file-name.tar.gz", emptyRegex) {
			t.Errorf("Empty regex should match any binary asset")
		}
	})

	t.Run("system pattern only or CPU pattern only", func(t *testing.T) {
		systemOnly := ArchitectureRegex{SystemPattern: "(darwin)"}
		if !MatchesArchitecture("myapp-darwin-unknown.tar.gz", systemOnly) {
			t.Errorf("Expected systemOnly match")
		}
		if MatchesArchitecture("myapp-linux-unknown.tar.gz", systemOnly) {
			t.Errorf("Expected systemOnly non-match")
		}

		cpuOnly := ArchitectureRegex{CPUPattern: "(arm64)"}
		if !MatchesArchitecture("myapp-unknown-arm64.tar.gz", cpuOnly) {
			t.Errorf("Expected cpuOnly match")
		}
		if MatchesArchitecture("myapp-unknown-x64.tar.gz", cpuOnly) {
			t.Errorf("Expected cpuOnly non-match")
		}
	})
}

func TestMatchesArchitecture_FZFAssets(t *testing.T) {
	assets := []string{
		"fzf-0.66.0-android_arm64.tar.gz",
		"fzf-0.66.0-darwin_amd64.tar.gz",
		"fzf-0.66.0-darwin_arm64.tar.gz",
		"fzf-0.66.0-freebsd_amd64.tar.gz",
		"fzf-0.66.0-linux_amd64.tar.gz",
		"fzf-0.66.0-linux_arm64.tar.gz",
		"fzf-0.66.0-linux_armv5.tar.gz",
		"fzf-0.66.0-linux_armv6.tar.gz",
		"fzf-0.66.0-linux_armv7.tar.gz",
		"fzf-0.66.0-linux_loong64.tar.gz",
		"fzf-0.66.0-linux_ppc64le.tar.gz",
		"fzf-0.66.0-linux_s390x.tar.gz",
		"fzf-0.66.0-openbsd_amd64.tar.gz",
		"fzf-0.66.0-windows_amd64.zip",
		"fzf-0.66.0-windows_arm64.zip",
		"fzf-0.66.0-windows_armv5.zip",
		"fzf-0.66.0-windows_armv6.zip",
		"fzf-0.66.0-windows_armv7.zip",
		"fzf_0.66.0_checksums.txt",
	}

	tests := []struct {
		os       string
		arch     string
		expected []string
	}{
		{OSDarwin, ArchARM64, []string{"fzf-0.66.0-darwin_arm64.tar.gz"}},
		{OSDarwin, ArchAMD64, []string{"fzf-0.66.0-darwin_amd64.tar.gz"}},
		{OSLinux, ArchAMD64, []string{"fzf-0.66.0-linux_amd64.tar.gz"}},
		{OSLinux, ArchARM64, []string{"fzf-0.66.0-linux_arm64.tar.gz"}},
		{"windows", ArchAMD64, []string{"fzf-0.66.0-windows_amd64.zip"}},
		{"windows", ArchARM64, []string{"fzf-0.66.0-windows_arm64.zip"}},
	}

	for _, tt := range tests {
		t.Run(tt.os+"_"+tt.arch, func(t *testing.T) {
			regex := GetArchitectureRegex(SystemInfo{OS: tt.os, Arch: tt.arch})
			var matched []string
			for _, asset := range assets {
				if MatchesArchitecture(asset, regex) {
					matched = append(matched, asset)
				}
			}
			if !reflect.DeepEqual(matched, tt.expected) {
				t.Errorf("Matches = %v, want %v", matched, tt.expected)
			}
		})
	}
}

func TestSelectBestMatch(t *testing.T) {
	t.Run("returns empty string when no assets match", func(t *testing.T) {
		sys := SystemInfo{OS: OSDarwin, Arch: ArchARM64}
		if got := SelectBestMatch(nil, sys); got != "" {
			t.Errorf("SelectBestMatch(nil) = %q, want empty string", got)
		}
		got := SelectBestMatch([]string{"tool-windows-x64.exe", "tool-linux-amd64.tar.gz"}, sys)
		if got != "" {
			t.Errorf("SelectBestMatch = %q, want empty string", got)
		}
	})

	t.Run("returns only matching asset", func(t *testing.T) {
		sys := SystemInfo{OS: OSDarwin, Arch: ArchARM64}
		assets := []string{"tool-darwin-arm64.tar.gz", "tool-linux-amd64.tar.gz", "tool-windows-x64.exe"}
		got := SelectBestMatch(assets, sys)
		if got != "tool-darwin-arm64.tar.gz" {
			t.Errorf("SelectBestMatch = %q, want tool-darwin-arm64.tar.gz", got)
		}
	})

	t.Run("returns empty string when only incompatible CPU assets match OS", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64}
		got := SelectBestMatch([]string{"tool-linux-arm64.tar.gz", "tool-windows-amd64.exe"}, sys)
		if got != "" {
			t.Errorf("SelectBestMatch = %q, want empty string for incompatible CPU", got)
		}
	})

	t.Run("architecture-agnostic asset without CPU identifier matches on Linux", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64}
		assets := []string{
			"onefetch-linux.tar.gz",
			"onefetch-mac.tar.gz",
			"onefetch-win.tar.gz",
		}
		got := SelectBestMatch(assets, sys)
		if got != "onefetch-linux.tar.gz" {
			t.Errorf("SelectBestMatch = %q, want %q", got, "onefetch-linux.tar.gz")
		}
	})

	t.Run("macOS universal binary vs specific", func(t *testing.T) {
		sys := SystemInfo{OS: OSDarwin, Arch: ArchARM64}
		assets := []string{
			"onefetch-linux.tar.gz",
			"onefetch-mac.tar.gz",
			"onefetch-win.tar.gz",
			"onefetch.sha256",
		}
		got := SelectBestMatch(assets, sys)
		if got != "onefetch-mac.tar.gz" {
			t.Errorf("SelectBestMatch = %q, want %q", got, "onefetch-mac.tar.gz")
		}
	})

	t.Run("Linux glibc vs musl ranking", func(t *testing.T) {
		sysGlibc := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}
		assets := []string{
			"tool-linux-amd64-musl.tar.gz",
			"tool-linux-amd64-gnu.tar.gz",
			"tool-linux-amd64.tar.gz",
		}
		gotGlibc := SelectBestMatch(assets, sysGlibc)
		if gotGlibc != "tool-linux-amd64-gnu.tar.gz" {
			t.Errorf("SelectBestMatch for glibc = %q, want %q", gotGlibc, "tool-linux-amd64-gnu.tar.gz")
		}

		sysMusl := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcMusl}
		gotMusl := SelectBestMatch(assets, sysMusl)
		if gotMusl != "tool-linux-amd64-musl.tar.gz" {
			t.Errorf("SelectBestMatch for musl = %q, want %q", gotMusl, "tool-linux-amd64-musl.tar.gz")
		}
	})

	t.Run("prefer generic Linux asset over musl when libc is gnu", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}
		assets := []string{"bun-linux-x64-musl-baseline.zip", "bun-linux-x64-baseline.zip", "bun-darwin-aarch64.zip"}
		got := SelectBestMatch(assets, sys)
		if got != "bun-linux-x64-baseline.zip" {
			t.Errorf("SelectBestMatch = %q, want bun-linux-x64-baseline.zip", got)
		}
	})

	t.Run("ignore Android-targeted Linux assets", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}
		assets := []string{"bun-linux-x64-android-baseline.zip", "bun-linux-x64-baseline.zip", "bun-darwin-aarch64.zip"}
		got := SelectBestMatch(assets, sys)
		if got != "bun-linux-x64-baseline.zip" {
			t.Errorf("SelectBestMatch = %q, want bun-linux-x64-baseline.zip", got)
		}
	})

	t.Run("select the Linux asset of a tool with Android in its name", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}
		assets := []string{
			"android-fleet_0.1.2_darwin_arm64.tar.gz",
			"android-fleet_0.1.2_linux_amd64.tar.gz",
			"android-fleet_0.1.2_linux_arm64.tar.gz",
			"checksums.txt",
		}
		got := SelectBestMatch(assets, sys)
		if got != "android-fleet_0.1.2_linux_amd64.tar.gz" {
			t.Errorf("SelectBestMatch = %q, want android-fleet_0.1.2_linux_amd64.tar.gz", got)
		}
	})

	t.Run("prefer mingw variant for Windows", func(t *testing.T) {
		sys := SystemInfo{OS: "windows", Arch: ArchAMD64}
		assets := []string{"tool-windows-x64-msys.zip", "tool-windows-x64-mingw.zip", "tool-linux-amd64.tar.gz"}
		got := SelectBestMatch(assets, sys)
		if got != "tool-windows-x64-mingw.zip" {
			t.Errorf("SelectBestMatch = %q, want tool-windows-x64-mingw.zip", got)
		}
	})

	t.Run("exclude non-binary files", func(t *testing.T) {
		sys := SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}
		assets := []string{
			"tool-linux-amd64.tar.gz.sha256",
			"tool-linux-amd64.tar.gz.sig",
			"tool-linux-amd64.tar.gz.sbom",
			"tool-linux-amd64.pem",
			"SHASUMS256.txt",
			"caddy_2.9.1_buildable-artifact.tar.gz",
			"tool-linux-amd64.flatpak",
			"tool-linux-amd64.tar.gz",
		}
		got := SelectBestMatch(assets, sys)
		if got != "tool-linux-amd64.tar.gz" {
			t.Errorf("SelectBestMatch = %q, want tool-linux-amd64.tar.gz", got)
		}
	})

	t.Run("prefer an extractable archive over a raw sibling", func(t *testing.T) {
		tests := []struct {
			name   string
			sys    SystemInfo
			assets []string
			want   string
		}{
			{
				"macOS: raw binary listed first loses to the tarball",
				SystemInfo{OS: OSDarwin, Arch: ArchARM64},
				[]string{"tool-darwin-arm64", "tool-darwin-arm64.tar.xz"},
				"tool-darwin-arm64.tar.xz",
			},
			{
				"Linux: raw binary listed first loses to the tarball of the same libc",
				SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu},
				[]string{"tool-linux-amd64-gnu", "tool-linux-amd64-gnu.tar.gz"},
				"tool-linux-amd64-gnu.tar.gz",
			},
			{
				"Linux: libc fit outranks the archive preference",
				SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu},
				[]string{"tool-linux-amd64-gnu", "tool-linux-amd64-musl.tar.gz"},
				"tool-linux-amd64-gnu",
			},
			{
				"macOS: CPU fit outranks the archive preference",
				SystemInfo{OS: OSDarwin, Arch: ArchARM64},
				[]string{"tool-darwin-arm64", "tool-darwin-x86_64.zip"},
				"tool-darwin-arm64",
			},
			{
				"raw binary is still chosen when no archive exists",
				SystemInfo{OS: OSDarwin, Arch: ArchARM64},
				[]string{"tool-darwin-arm64", "tool-darwin-arm64.sha256"},
				"tool-darwin-arm64",
			},
			{
				"an archive the extractor cannot open is not preferred",
				SystemInfo{OS: OSDarwin, Arch: ArchARM64},
				[]string{"tool-darwin-arm64", "tool-darwin-arm64.7z"},
				"tool-darwin-arm64",
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if got := SelectBestMatch(tt.assets, tt.sys); got != tt.want {
					t.Errorf("SelectBestMatch(%v) = %q, want %q", tt.assets, got, tt.want)
				}
			})
		}
	})

	t.Run("cargo-dist release with self-updater binaries", func(t *testing.T) {
		// henriklovhaug/md-tui v0.10.4, recorded with gh release view --json assets.
		assets := []string{
			"dist-manifest.json",
			"md-tui-aarch64-apple-darwin-update",
			"md-tui-aarch64-apple-darwin.tar.xz",
			"md-tui-aarch64-apple-darwin.tar.xz.sha256",
			"md-tui-aarch64-unknown-linux-gnu-update",
			"md-tui-aarch64-unknown-linux-gnu.tar.xz",
			"md-tui-aarch64-unknown-linux-gnu.tar.xz.sha256",
			"md-tui-installer.ps1",
			"md-tui-installer.sh",
			"md-tui-x86_64-apple-darwin-update",
			"md-tui-x86_64-apple-darwin.tar.xz",
			"md-tui-x86_64-apple-darwin.tar.xz.sha256",
			"md-tui-x86_64-pc-windows-msvc-update",
			"md-tui-x86_64-pc-windows-msvc.zip",
			"md-tui-x86_64-pc-windows-msvc.zip.sha256",
			"md-tui-x86_64-unknown-linux-gnu-update",
			"md-tui-x86_64-unknown-linux-gnu.tar.xz",
			"md-tui-x86_64-unknown-linux-gnu.tar.xz.sha256",
			"md-tui-x86_64-unknown-linux-musl-update",
			"md-tui-x86_64-unknown-linux-musl.tar.xz",
			"md-tui-x86_64-unknown-linux-musl.tar.xz.sha256",
			"sha256.sum",
			"source.tar.gz",
			"source.tar.gz.sha256",
		}
		tests := []struct {
			sys  SystemInfo
			want string
		}{
			{SystemInfo{OS: OSDarwin, Arch: ArchARM64}, "md-tui-aarch64-apple-darwin.tar.xz"},
			{SystemInfo{OS: OSDarwin, Arch: ArchAMD64}, "md-tui-x86_64-apple-darwin.tar.xz"},
			{SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcGnu}, "md-tui-x86_64-unknown-linux-gnu.tar.xz"},
			{SystemInfo{OS: OSLinux, Arch: ArchAMD64, Libc: LibcMusl}, "md-tui-x86_64-unknown-linux-musl.tar.xz"},
			{SystemInfo{OS: OSLinux, Arch: ArchARM64, Libc: LibcGnu}, "md-tui-aarch64-unknown-linux-gnu.tar.xz"},
		}
		for _, tt := range tests {
			t.Run(tt.sys.OS+"_"+tt.sys.Arch+"_"+tt.sys.Libc, func(t *testing.T) {
				if got := SelectBestMatch(assets, tt.sys); got != tt.want {
					t.Errorf("SelectBestMatch = %q, want %q", got, tt.want)
				}
			})
		}
	})
}

func TestFilterNonBinaryAssets(t *testing.T) {
	t.Run("returns all assets when all are non-binary", func(t *testing.T) {
		assets := []string{"checksums.txt", "tool.sha256", "signature.sig"}
		got := filterNonBinaryAssets(assets)
		if len(got) != len(assets) {
			t.Fatalf("expected all assets returned when none are binary, got: %v", got)
		}
	})

	t.Run("filters out non-binary assets when binary exists", func(t *testing.T) {
		assets := []string{"checksums.txt", "tool-linux-amd64.tar.gz"}
		got := filterNonBinaryAssets(assets)
		if len(got) != 1 || got[0] != "tool-linux-amd64.tar.gz" {
			t.Fatalf("expected only binary asset, got: %v", got)
		}
	})
}

func TestApplySoftFilter(t *testing.T) {
	t.Run("invalid regex pattern returns candidates unchanged", func(t *testing.T) {
		candidates := []string{"foo", "bar"}
		got := applySoftFilter(candidates, "[invalid")
		if len(got) != len(candidates) {
			t.Fatalf("expected candidates unchanged on invalid regex, got %v", got)
		}
	})

	t.Run("no matches returns candidates unchanged", func(t *testing.T) {
		candidates := []string{"foo", "bar"}
		got := applySoftFilter(candidates, "baz")
		if len(got) != len(candidates) {
			t.Fatalf("expected candidates unchanged on no matches, got %v", got)
		}
	})
}

func TestRankLinuxVariant(t *testing.T) {
	tests := []struct {
		name    string
		variant linuxVariant
		libc    string
		want    int
	}{
		{"glibc system prefers gnu", variantGnu, LibcGnu, 0},
		{"glibc system secondary generic", variantGeneric, LibcGnu, 1},
		{"glibc system dislikes musl", variantMusl, LibcGnu, 2},
		{"musl system prefers musl", variantMusl, LibcMusl, 0},
		{"musl system secondary generic", variantGeneric, LibcMusl, 1},
		{"musl system dislikes gnu", variantGnu, LibcMusl, 2},
		{"unknown libc prefers generic", variantGeneric, LibcUnknown, 0},
		{"unknown libc secondary gnu", variantGnu, LibcUnknown, 1},
		{"unknown libc dislikes musl", variantMusl, LibcUnknown, 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rankLinuxVariant(tt.variant, tt.libc); got != tt.want {
				t.Errorf("rankLinuxVariant(%s, %s) = %d, want %d", tt.variant, tt.libc, got, tt.want)
			}
		})
	}
}

func TestSelectBestLinuxMatch(t *testing.T) {
	if got := selectBestLinuxMatch(nil, LibcGnu); got != "" {
		t.Errorf("selectBestLinuxMatch(nil) = %q, want empty string", got)
	}
}
