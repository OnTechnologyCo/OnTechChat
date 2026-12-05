//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallerAutoUpdateHelpers(t *testing.T) {
	if compareInstallerSemVer("v1.15.55", "1.15.54") <= 0 {
		t.Fatal("expected newer semver > 0")
	}
	if compareInstallerSemVer("1.15.54", "1.15.54") != 0 {
		t.Fatal("expected equal semver == 0")
	}
	if compareInstallerSemVer("1.15.53", "1.15.54") >= 0 {
		t.Fatal("expected older semver < 0")
	}

	for _, okURL := range []string{
		"https://api.github.com/repos/OnTechnologyCo/OnTechChat/releases/latest",
		"https://github.com/OnTechnologyCo/OnTechChat/releases/download/v1.15.54/OnTechChat-Server-Setup-v1.15.54-x64.exe",
		"https://objects.githubusercontent.com/github-production-release-asset-123/file",
	} {
		if !allowedGitHubDownloadURL(okURL) {
			t.Fatalf("expected allowed GitHub URL: %s", okURL)
		}
	}
	for _, badURL := range []string{
		"http://github.com/OnTechnologyCo/OnTechChat/releases/latest",
		"https://evil.example.com/setup.exe",
		"https://user:pass@github.com/file",
		"https://github.com.evil.test/file",
	} {
		if allowedGitHubDownloadURL(badURL) {
			t.Fatalf("expected rejected URL: %s", badURL)
		}
	}

	wantHash := strings.Repeat("a", 64)
	sums := []byte(wantHash + "  OnTechChat-Server-Setup-v1.15.54-x64.exe\n" + strings.Repeat("b", 64) + "  other.apk\n")
	got, ok := parseSHA256SumsForFile(sums, "OnTechChat-Server-Setup-v1.15.54-x64.exe")
	if !ok || got != wantHash {
		t.Fatalf("parseSHA256SumsForFile failed: got=%q ok=%v", got, ok)
	}

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"schema_version":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !readServerAutoUpdateEnabled(cfgPath) {
		t.Fatal("expected auto_update enabled by default when omitted")
	}
	if err := os.WriteFile(cfgPath, []byte(`{"schema_version":2,"auto_update":{"enabled":false}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if readServerAutoUpdateEnabled(cfgPath) {
		t.Fatal("expected auto_update disabled when explicitly false")
	}
}
