package cliproxy

import (
	"context"
	"reflect"
	"testing"

	internalregistry "github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

func registeredModel(t *testing.T, authID, modelID string) *internalregistry.ModelInfo {
	t.Helper()
	for _, model := range internalregistry.GetGlobalRegistry().GetModelsForClient(authID) {
		if model != nil && model.ID == modelID {
			return model
		}
	}
	return nil
}

func TestRegisterModelsForAuth_ClaudeExtraModelsOnlyOnTheirAccount(t *testing.T) {
	service := &Service{cfg: &config.Config{
		OAuthExcludedModels: map[string][]string{"claude": {"claude-mythos-*"}},
	}}
	withExtras := &coreauth.Auth{
		ID: "auth-claude-extra-models", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth"},
	}
	coreauth.SetExtraModelsAttribute(withExtras, []coreauth.ExtraModel{
		{Name: "claude-mythos-5-2", Like: "claude-fable-5-2"},
		{Name: "claude-preview-x", DisplayName: "Preview X"},
		{Name: "claude-opus-5-5", Like: "claude-haiku-5-5"},
	})
	without := &coreauth.Auth{
		ID: "auth-claude-no-extra-models", Provider: "claude", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth"},
	}
	registry := internalregistry.GetGlobalRegistry()
	for _, auth := range []*coreauth.Auth{withExtras, without} {
		registry.UnregisterClient(auth.ID)
		id := auth.ID
		t.Cleanup(func() { registry.UnregisterClient(id) })
		service.registerModelsForAuth(context.Background(), auth)
	}

	mythos := registeredModel(t, withExtras.ID, "claude-mythos-5-2")
	if mythos == nil {
		t.Fatal("claude-mythos-5-2 not registered for the account that lists it")
	}
	fable := internalregistry.LookupStaticModelInfoByChannel("claude-fable-5-2", "claude")
	if fable == nil {
		t.Fatal("catalog has no claude-fable-5-2")
	}
	if !reflect.DeepEqual(mythos.Thinking, fable.Thinking) || mythos.ContextLength != fable.ContextLength || mythos.MaxCompletionTokens != fable.MaxCompletionTokens {
		t.Fatalf("mythos metadata %+v does not copy fable %+v", mythos, fable)
	}
	if mythos.UserDefined || mythos.MetadataModelID != "" || mythos.SourceModelID != "" || mythos.Description != "" || mythos.DisplayName != "claude-mythos-5-2" {
		t.Fatalf("mythos route fields = %+v, want a native model named after itself", mythos)
	}

	preview := registeredModel(t, withExtras.ID, "claude-preview-x")
	if preview == nil || !preview.UserDefined || preview.Type != "claude" || preview.DisplayName != "Preview X" {
		t.Fatalf("model unknown to the catalog = %+v, want a user-defined claude model", preview)
	}
	if opus := registeredModel(t, withExtras.ID, "claude-opus-5-5"); opus == nil || opus.DisplayName != "Claude Opus 5.5" {
		t.Fatalf("an extra model must not replace a catalog model: %+v", opus)
	}

	if !registry.ClientSupportsModel(withExtras.ID, "claude-mythos-5-2") {
		t.Fatal("routing does not see claude-mythos-5-2 on the listing account")
	}
	if registry.ClientSupportsModel(without.ID, "claude-mythos-5-2") || registeredModel(t, without.ID, "claude-mythos-5-2") != nil {
		t.Fatal("claude-mythos-5-2 leaked to an account that does not list it")
	}
}

func TestRegisterModelsForAuth_ExtraModelsIgnoredOutsideClaude(t *testing.T) {
	service := &Service{cfg: &config.Config{}}
	auth := &coreauth.Auth{
		ID: "auth-codex-extra-models", Provider: "codex", Status: coreauth.StatusActive,
		Attributes: map[string]string{"auth_kind": "oauth", "plan_type": "pro"},
	}
	coreauth.SetExtraModelsAttribute(auth, []coreauth.ExtraModel{{Name: "gpt-secret"}})
	registry := internalregistry.GetGlobalRegistry()
	registry.UnregisterClient(auth.ID)
	t.Cleanup(func() { registry.UnregisterClient(auth.ID) })
	service.registerModelsForAuth(context.Background(), auth)
	if registeredModel(t, auth.ID, "gpt-secret") != nil {
		t.Fatal("extra models are only supported on Claude accounts")
	}
}
