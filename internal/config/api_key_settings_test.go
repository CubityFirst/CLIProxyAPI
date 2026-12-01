package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestV8APIKeySettingsLoadAndSave(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	initialYAML := `config-version: 8
access:
  api-keys:
    - "existing-key"
    - "friend-key"
  # Per-key settings
  api-key-settings:
    - key: "friend-key"
      name: "Friend"
      excluded-credentials:
        - "claude-main.json"
      excluded-models:
        - "claude-mythos-*"
`
	if errWrite := os.WriteFile(configPath, []byte(initialYAML), 0o600); errWrite != nil {
		t.Fatal(errWrite)
	}
	cfg, errLoad := LoadConfigOptional(configPath, false)
	if errLoad != nil {
		t.Fatalf("load: %v", errLoad)
	}
	if want := []string{"existing-key", "friend-key"}; !reflect.DeepEqual(cfg.APIKeys, want) {
		t.Fatalf("api-keys = %v, want %v", cfg.APIKeys, want)
	}
	want := []APIKeySetting{{Key: "friend-key", Name: "Friend", ExcludedCredentials: []string{"claude-main.json"}, ExcludedModels: []string{"claude-mythos-*"}}}
	if !reflect.DeepEqual(cfg.APIKeySettings, want) {
		t.Fatalf("api-key-settings = %+v, want %+v", cfg.APIKeySettings, want)
	}

	cfg.APIKeySettings = append(cfg.APIKeySettings, APIKeySetting{Key: "existing-key", Name: "Me"})
	if errSave := SaveConfigPreserveComments(configPath, cfg); errSave != nil {
		t.Fatalf("save: %v", errSave)
	}
	saved, errRead := os.ReadFile(configPath)
	if errRead != nil {
		t.Fatal(errRead)
	}
	text := string(saved)
	if !strings.Contains(text, "# Per-key settings") {
		t.Errorf("save dropped the comment:\n%s", text)
	}
	if strings.Count(text, "api-key-settings:") != 1 || strings.Contains(text, "\napi-key-settings:") {
		t.Errorf("api-key-settings must stay under access only:\n%s", text)
	}
	reloaded, errReload := LoadConfigOptional(configPath, false)
	if errReload != nil {
		t.Fatalf("reload: %v\n%s", errReload, text)
	}
	if !reflect.DeepEqual(reloaded.APIKeys, cfg.APIKeys) || !reflect.DeepEqual(reloaded.APIKeySettings, cfg.APIKeySettings) {
		t.Fatalf("round trip: keys %v settings %+v, want %v %+v", reloaded.APIKeys, reloaded.APIKeySettings, cfg.APIKeys, cfg.APIKeySettings)
	}
}

func TestV8ConfigWithoutAPIKeySettingsIsUnchanged(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	initialYAML := "config-version: 8\naccess:\n  api-keys:\n    - \"existing-key\"\n"
	if errWrite := os.WriteFile(configPath, []byte(initialYAML), 0o600); errWrite != nil {
		t.Fatal(errWrite)
	}
	cfg, errLoad := LoadConfigOptional(configPath, false)
	if errLoad != nil {
		t.Fatalf("load: %v", errLoad)
	}
	if len(cfg.APIKeySettings) != 0 {
		t.Fatalf("api-key-settings = %+v, want none", cfg.APIKeySettings)
	}
	if errSave := SaveConfigPreserveComments(configPath, cfg); errSave != nil {
		t.Fatalf("save: %v", errSave)
	}
	saved, _ := os.ReadFile(configPath)
	if strings.Contains(string(saved), "api-key-settings") {
		t.Fatalf("save added an empty api-key-settings section:\n%s", saved)
	}
}
