package auth

import (
	"context"
	"testing"

	internalconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// newTwoClaudeAccountManager registers two Claude accounts; only the first serves
// claude-mythos-5-2, as an account-specific extra model would.
func newTwoClaudeAccountManager(t *testing.T) (*Manager, *[]string) {
	t.Helper()
	t.Cleanup(func() { applyClientKeySettings(nil) })
	manager := NewManager(nil, nil, nil)
	var picked []string
	manager.RegisterExecutor(&recordingSIWCExecutor{
		id: "claude",
		onExecute: func(_ context.Context, auth *Auth, _ cliproxyexecutor.Request, _ cliproxyexecutor.Options) (cliproxyexecutor.Response, error) {
			picked = append(picked, auth.ID)
			return cliproxyexecutor.Response{Payload: []byte(`{"ok":true}`)}, nil
		},
	})
	reg := registry.GetGlobalRegistry()
	for _, account := range []struct {
		id     string
		models []string
	}{
		{"claude-with-mythos.json", []string{"claude-opus-5-5", "claude-mythos-5-2"}},
		{"claude-without-mythos.json", []string{"claude-opus-5-5"}},
	} {
		models := make([]*registry.ModelInfo, 0, len(account.models))
		for _, id := range account.models {
			models = append(models, &registry.ModelInfo{ID: id})
		}
		reg.RegisterClient(account.id, "claude", models)
		id := account.id
		t.Cleanup(func() { reg.UnregisterClient(id) })
		auth := &Auth{ID: account.id, FileName: account.id, Provider: "claude", Status: StatusActive, Metadata: map[string]any{"type": "claude"}}
		if _, err := manager.Register(context.Background(), auth); err != nil {
			t.Fatalf("Register %s: %v", account.id, err)
		}
	}
	return manager, &picked
}

func executeClaude(ctx context.Context, manager *Manager, model string) error {
	_, err := manager.Execute(ctx, []string{"claude"}, cliproxyexecutor.Request{
		Model:   model,
		Payload: []byte(`{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`),
	}, cliproxyexecutor.Options{SourceFormat: sdktranslator.FromString("openai")})
	return err
}

func TestAccountSpecificModelOnlyReachesItsAccount(t *testing.T) {
	manager, picked := newTwoClaudeAccountManager(t)
	for i := 0; i < 10; i++ {
		if err := executeClaude(context.Background(), manager, "claude-mythos-5-2"); err != nil {
			t.Fatalf("mythos request %d: %v", i, err)
		}
	}
	for _, id := range *picked {
		if id != "claude-with-mythos.json" {
			t.Fatalf("mythos request went to %s; picks = %v", id, *picked)
		}
	}
}

func TestClientKeyExcludedCredentialsAreNeverSelected(t *testing.T) {
	manager, picked := newTwoClaudeAccountManager(t)
	manager.SetConfig(&internalconfig.Config{SDKConfig: internalconfig.SDKConfig{
		APIKeys: []string{"key-restricted", "key-open"},
		APIKeySettings: []internalconfig.APIKeySetting{
			{Key: "key-restricted", Name: "Restricted", ExcludedCredentials: []string{" claude-with-mythos.json "}},
		},
	}})
	restricted := coreusage.WithAPIKey(context.Background(), "key-restricted")

	for i := 0; i < 10; i++ {
		if err := executeClaude(restricted, manager, "claude-opus-5-5"); err != nil {
			t.Fatalf("restricted opus request %d: %v", i, err)
		}
	}
	for _, id := range *picked {
		if id != "claude-without-mythos.json" {
			t.Fatalf("restricted key used excluded credential %s; picks = %v", id, *picked)
		}
	}

	// The only account serving the model is excluded for this key, so nothing else may take it.
	*picked = nil
	if err := executeClaude(restricted, manager, "claude-mythos-5-2"); err == nil {
		t.Fatalf("restricted key reached claude-mythos-5-2 through %v", *picked)
	}
	if len(*picked) != 0 {
		t.Fatalf("restricted mythos request executed on %v", *picked)
	}

	// Other keys, and requests without a key, keep every credential.
	for _, ctx := range []context.Context{coreusage.WithAPIKey(context.Background(), "key-open"), context.Background()} {
		*picked = nil
		for i := 0; i < 6; i++ {
			if err := executeClaude(ctx, manager, "claude-opus-5-5"); err != nil {
				t.Fatalf("open opus request %d: %v", i, err)
			}
		}
		seen := map[string]bool{}
		for _, id := range *picked {
			seen[id] = true
		}
		if !seen["claude-with-mythos.json"] || !seen["claude-without-mythos.json"] {
			t.Fatalf("unrestricted requests should rotate over both accounts, picks = %v", *picked)
		}
	}

	// Removing the setting lifts the exclusion.
	manager.SetConfig(&internalconfig.Config{SDKConfig: internalconfig.SDKConfig{APIKeys: []string{"key-restricted"}}})
	*picked = nil
	if err := executeClaude(restricted, manager, "claude-mythos-5-2"); err != nil {
		t.Fatalf("mythos after removing the exclusion: %v", err)
	}
}
