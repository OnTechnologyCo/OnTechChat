package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateConfigurationUpgradesLegacyAITimeouts(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := defaults()
	cfg.DataDir = filepath.Join(dir, "private")
	cfg.configPath = cfgPath
	cfg.AuthRetentionMigrated180 = true
	cfg.AITimeoutsMigrated = false
	cfg.Agent.TimeoutSeconds = 300
	cfg.AI.RequestTimeoutSeconds = 120
	for i := range cfg.AI.Providers {
		switch cfg.AI.Providers[i].Type {
		case "antigravity_cli", "codex_cli", "claude_cli":
			cfg.AI.Providers[i].TimeoutSeconds = 180
		case "openai_compatible":
			cfg.AI.Providers[i].TimeoutSeconds = 120
		}
	}
	raw, err := configBytes(cfg)
	if err != nil {
		t.Fatalf("configBytes: %v", err)
	}
	if err := os.WriteFile(cfgPath, raw, 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	store, err := openStore(cfg.DataDir)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	defer store.Close()

	loaded, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	migrated, err := migrateConfiguration(loaded, store)
	if err != nil {
		t.Fatalf("migrateConfiguration: %v", err)
	}
	if !migrated.AITimeoutsMigrated {
		t.Fatal("expected AITimeoutsMigrated=true")
	}
	if migrated.Agent.TimeoutSeconds != 3600 {
		t.Fatalf("expected agent timeout 3600, got %d", migrated.Agent.TimeoutSeconds)
	}
	if migrated.AI.RequestTimeoutSeconds != 600 {
		t.Fatalf("expected ai request timeout 600, got %d", migrated.AI.RequestTimeoutSeconds)
	}
	for _, p := range migrated.AI.Providers {
		switch p.Type {
		case "antigravity_cli", "codex_cli", "claude_cli":
			if p.TimeoutSeconds != 600 {
				t.Fatalf("expected CLI provider %s timeout 600, got %d", p.ID, p.TimeoutSeconds)
			}
		case "openai_compatible":
			if p.TimeoutSeconds != 300 {
				t.Fatalf("expected openai provider %s timeout 300, got %d", p.ID, p.TimeoutSeconds)
			}
		}
	}

	// Reload from disk to ensure persistence succeeded.
	reloaded, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if !reloaded.AITimeoutsMigrated || reloaded.Agent.TimeoutSeconds != 3600 || reloaded.AI.RequestTimeoutSeconds != 600 {
		t.Fatalf("persisted config mismatch: migrated=%v agent=%d ai=%d", reloaded.AITimeoutsMigrated, reloaded.Agent.TimeoutSeconds, reloaded.AI.RequestTimeoutSeconds)
	}
}

func TestMigrateConfigurationPreservesCustomAITimeouts(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := defaults()
	cfg.DataDir = filepath.Join(dir, "private")
	cfg.configPath = cfgPath
	cfg.AuthRetentionMigrated180 = true
	cfg.AITimeoutsMigrated = false
	cfg.Agent.TimeoutSeconds = 450
	cfg.AI.RequestTimeoutSeconds = 95
	for i := range cfg.AI.Providers {
		cfg.AI.Providers[i].TimeoutSeconds = 240
	}
	raw, err := configBytes(cfg)
	if err != nil {
		t.Fatalf("configBytes: %v", err)
	}
	if err := os.WriteFile(cfgPath, raw, 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	store, err := openStore(cfg.DataDir)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	defer store.Close()

	loaded, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	migrated, err := migrateConfiguration(loaded, store)
	if err != nil {
		t.Fatalf("migrateConfiguration: %v", err)
	}
	if migrated.Agent.TimeoutSeconds != 450 || migrated.AI.RequestTimeoutSeconds != 95 {
		t.Fatalf("custom timeouts should be preserved: agent=%d ai=%d", migrated.Agent.TimeoutSeconds, migrated.AI.RequestTimeoutSeconds)
	}
	for _, p := range migrated.AI.Providers {
		if p.TimeoutSeconds != 240 {
			t.Fatalf("custom provider %s timeout should be preserved, got %d", p.ID, p.TimeoutSeconds)
		}
	}
}

func TestFormatAgentToolStartNoteNeverLeaksTypedSecrets(t *testing.T) {
	note := formatAgentToolStartNote(AgentToolCall{
		Name:    "browser.type",
		Target:  "#password-input",
		Content: "SuperSecretPassword!123",
	})
	if !strings.Contains(note, "#password-input") {
		t.Fatalf("expected target in note, got %q", note)
	}
	if strings.Contains(note, "SuperSecretPassword") {
		t.Fatalf("secret content leaked in activity log note: %q", note)
	}
	openNote := formatAgentToolStartNote(AgentToolCall{
		Name:   "browser.open",
		Target: "https://example.com/dashboard",
	})
	if !strings.Contains(openNote, "https://example.com/dashboard") {
		t.Fatalf("expected URL in browser.open note, got %q", openNote)
	}
}

func TestAppendBoundedAgentLogTimestampsAndCap(t *testing.T) {
	var logs []string
	for i := 0; i < 75; i++ {
		logs = appendBoundedAgentLog(logs, "단계 진행")
	}
	if len(logs) != 60 {
		t.Fatalf("expected bounded log length 60, got %d", len(logs))
	}
	if !strings.HasPrefix(logs[0], "[") || !strings.Contains(logs[0], "] 단계 진행") {
		t.Fatalf("expected timestamped log line, got %q", logs[0])
	}
}
