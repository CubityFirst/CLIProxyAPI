package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestOAuthExtraModels_V8LoadAndSave(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	initialYAML := `config-version: 8
oauth:
  # Stopgap models
  extra-models:
    Claude:
      - name: " claude-opus-5-6 "
        like: "claude-opus-5-5"
      - name: "claude-opus-5-6"
`
	if errWrite := os.WriteFile(configPath, []byte(initialYAML), 0o600); errWrite != nil {
		t.Fatalf("os.WriteFile error = %v", errWrite)
	}

	cfg, errLoad := config.LoadConfig(configPath)
	if errLoad != nil {
		t.Fatalf("LoadConfig error = %v", errLoad)
	}
	got := cfg.OAuthExtraModels["claude"]
	if len(got) != 1 || got[0].Name != "claude-opus-5-6" || got[0].Like != "claude-opus-5-5" {
		t.Fatalf("loaded oauth extra models = %#v", cfg.OAuthExtraModels)
	}

	cfg.OAuthExtraModels["claude"] = append(cfg.OAuthExtraModels["claude"], config.OAuthExtraModel{Name: "claude-sonnet-5-6", Like: "claude-sonnet-5-5"})
	if errSave := config.SaveConfigPreserveComments(configPath, cfg); errSave != nil {
		t.Fatalf("SaveConfigPreserveComments error = %v", errSave)
	}
	saved, errRead := os.ReadFile(configPath)
	if errRead != nil {
		t.Fatalf("os.ReadFile error = %v", errRead)
	}
	if text := string(saved); !strings.Contains(text, "claude-sonnet-5-6") || !strings.Contains(text, "# Stopgap models") {
		t.Fatalf("saved config lost the update or comment:\n%s", text)
	}

	reloaded, errReload := config.LoadConfig(configPath)
	if errReload != nil {
		t.Fatalf("LoadConfig after save error = %v", errReload)
	}
	if len(reloaded.OAuthExtraModels["claude"]) != 2 {
		t.Fatalf("reloaded oauth extra models = %#v", reloaded.OAuthExtraModels)
	}
}
