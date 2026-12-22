package cliproxy

import (
	"context"
	"reflect"
	"testing"

	internalconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	internalregistry "github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

func TestRegisterModelsForAuth_ConfigExtraModelsOnEveryOAuthAccount(t *testing.T) {
	service := &Service{cfg: &config.Config{
		OAuthExtraModels: map[string][]config.OAuthExtraModel{
			"claude": {
				{Name: "claude-opus-9-9", Like: "claude-opus-5-5"},
				{Name: "claude-preview-y", DisplayName: "Preview Y"},
				{Name: "claude-opus-5-5", Like: "claude-haiku-5-5"},
			},
		},
	}}
	first := &coreauth.Auth{
		ID: "auth-claude-config-extra-1", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth"},
	}
	second := &coreauth.Auth{
		ID: "auth-claude-config-extra-2", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth"},
	}
	apiKey := &coreauth.Auth{
		ID: "auth-claude-config-extra-apikey", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "apikey", "api_key": "sk-test"},
	}
	registry := internalregistry.GetGlobalRegistry()
	for _, auth := range []*coreauth.Auth{first, second, apiKey} {
		registry.UnregisterClient(auth.ID)
		id := auth.ID
		t.Cleanup(func() { registry.UnregisterClient(id) })
		service.registerModelsForAuth(context.Background(), auth)
	}

	opus := internalregistry.LookupStaticModelInfoByChannel("claude-opus-5-5", "claude")
	if opus == nil {
		t.Fatal("catalog has no claude-opus-5-5")
	}
	for _, auth := range []*coreauth.Auth{first, second} {
		extra := registeredModel(t, auth.ID, "claude-opus-9-9")
		if extra == nil {
			t.Fatalf("claude-opus-9-9 not registered for %s", auth.ID)
		}
		if !reflect.DeepEqual(extra.Thinking, opus.Thinking) || extra.ContextLength != opus.ContextLength || extra.UserDefined {
			t.Fatalf("claude-opus-9-9 metadata %+v does not copy claude-opus-5-5", extra)
		}
		if preview := registeredModel(t, auth.ID, "claude-preview-y"); preview == nil || !preview.UserDefined || preview.DisplayName != "Preview Y" {
			t.Fatalf("model unknown to the catalog = %+v, want a user-defined claude model", preview)
		}
		if catalog := registeredModel(t, auth.ID, "claude-opus-5-5"); catalog == nil || catalog.DisplayName != "Claude Opus 5.5" {
			t.Fatalf("an extra model must not replace a catalog model: %+v", catalog)
		}
		if !registry.ClientSupportsModel(auth.ID, "claude-opus-9-9") {
			t.Fatalf("routing does not see claude-opus-9-9 on %s", auth.ID)
		}
	}
	if registeredModel(t, apiKey.ID, "claude-opus-9-9") != nil {
		t.Fatal("oauth-extra-models must not apply to API-key credentials")
	}
}

func TestRegisterModelsForAuth_ConfigExtraModelsRespectExclusions(t *testing.T) {
	service := &Service{cfg: &config.Config{
		OAuthExcludedModels: map[string][]string{"claude": {"claude-preview-*"}},
		OAuthExtraModels: map[string][]config.OAuthExtraModel{
			"claude": {
				{Name: "claude-opus-9-9", Like: "claude-opus-5-5"},
				{Name: "claude-preview-z"},
			},
		},
	}}
	// Inherits the global exclusions.
	global := &coreauth.Auth{
		ID: "auth-claude-config-extra-global-excl", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth"},
	}
	// Its own list replaces the global exclusions.
	own := &coreauth.Auth{
		ID: "auth-claude-config-extra-own-excl", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth", "excluded_models": "claude-opus-9-9"},
	}
	registry := internalregistry.GetGlobalRegistry()
	for _, auth := range []*coreauth.Auth{global, own} {
		registry.UnregisterClient(auth.ID)
		id := auth.ID
		t.Cleanup(func() { registry.UnregisterClient(id) })
		service.registerModelsForAuth(context.Background(), auth)
	}

	if registeredModel(t, global.ID, "claude-preview-z") != nil {
		t.Fatal("a global exclusion must keep claude-preview-z off the account")
	}
	if registeredModel(t, global.ID, "claude-opus-9-9") == nil {
		t.Fatal("claude-opus-9-9 is not excluded and must be registered")
	}
	if registeredModel(t, own.ID, "claude-opus-9-9") != nil {
		t.Fatal("the account's own exclusion must keep claude-opus-9-9 off it")
	}
	if registeredModel(t, own.ID, "claude-preview-z") == nil {
		t.Fatal("the account's own exclusions replace the global ones, so claude-preview-z must be registered")
	}
}

func TestNormalizeOAuthExtraModels(t *testing.T) {
	got := internalconfig.NormalizeOAuthExtraModels(map[string][]internalconfig.OAuthExtraModel{
		" Claude ": {
			{Name: " claude-opus-9-9 ", Like: " claude-opus-5-5 "},
			{Name: "CLAUDE-OPUS-9-9"},
			{Name: "  "},
		},
		"codex": {{Name: ""}},
		"":      {{Name: "x"}},
	})
	want := map[string][]internalconfig.OAuthExtraModel{
		"claude": {{Name: "claude-opus-9-9", Like: "claude-opus-5-5"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeOAuthExtraModels = %+v, want %+v", got, want)
	}
}
