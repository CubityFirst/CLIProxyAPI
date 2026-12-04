package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/interfaces"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	sdkconfig "github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func newClientKeyModelsHandler(t *testing.T) *BaseAPIHandler {
	t.Helper()
	const clientID = "test-client-key-models-claude"
	modelRegistry := registry.GetGlobalRegistry()
	modelRegistry.RegisterClient(clientID, "claude", []*registry.ModelInfo{
		{ID: "claude-mythos-5-2", Created: time.Now().Unix()},
		{ID: "claude-opus-5-5", Created: time.Now().Unix()},
		{ID: "team/claude-mythos-5-2", Created: time.Now().Unix()},
	})
	t.Cleanup(func() { modelRegistry.UnregisterClient(clientID) })
	return NewBaseAPIHandlers(&sdkconfig.SDKConfig{
		APIKeys: []string{"key-limited", "key-open"},
		APIKeySettings: []sdkconfig.APIKeySetting{
			{Key: "key-limited", ExcludedModels: []string{" Claude-Mythos-* "}},
		},
	}, nil)
}

func TestProvidersForExecutionRefusesModelsExcludedForTheKey(t *testing.T) {
	handler := newClientKeyModelsHandler(t)
	limited := coreusage.WithAPIKey(context.Background(), "key-limited")

	for _, model := range []string{"claude-mythos-5-2", "CLAUDE-MYTHOS-5-2", "claude-mythos-5-2(high)", "team/claude-mythos-5-2"} {
		_, _, errMsg := handler.providersForExecution(limited, model, model, false, modelRouteDecision{}, modelExecutionOptions{})
		if errMsg == nil || errMsg.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: error = %+v, want 403", model, errMsg)
		}
		body := errMsg.Error.Error()
		if got := ojson.Get(body, "error.code").String(); got != "model_not_allowed" {
			t.Fatalf("%s: code = %q in %s", model, got, body)
		}
		if !strings.Contains(ojson.Get(body, "error.message").String(), "not available for this API key") {
			t.Fatalf("%s: message in %s", model, body)
		}
	}

	// A model router cannot reach an excluded model under another name.
	_, _, errMsg := handler.providersForExecution(limited, "fast", "fast", false, modelRouteDecision{Provider: "claude", Model: "claude-mythos-5-2"}, modelExecutionOptions{})
	if errMsg == nil || errMsg.StatusCode != http.StatusForbidden {
		t.Fatalf("routed to an excluded model: error = %+v", errMsg)
	}

	if _, _, errMsg := handler.providersForExecution(limited, "claude-opus-5-5", "claude-opus-5-5", false, modelRouteDecision{}, modelExecutionOptions{}); errMsg != nil {
		t.Fatalf("other models stay available to the key: %+v", errMsg)
	}
	for _, ctx := range []context.Context{coreusage.WithAPIKey(context.Background(), "key-open"), context.Background()} {
		providers, _, errMsg := handler.providersForExecution(ctx, "claude-mythos-5-2", "claude-mythos-5-2", false, modelRouteDecision{}, modelExecutionOptions{})
		if errMsg != nil || len(providers) == 0 {
			t.Fatalf("other keys keep the model: providers=%v error=%+v", providers, errMsg)
		}
	}
}

func TestDecisionsRequestsRefuseModelsExcludedForTheKey(t *testing.T) {
	handler := newClientKeyModelsHandler(t)
	handler.AuthManager = coreauth.NewManager(nil, nil, nil)
	execute := func(key string) *interfaces.ErrorMessage {
		t.Helper()
		_, errMsg := handler.ExecuteModel(coreusage.WithAPIKey(context.Background(), key), ModelExecutionRequest{
			EntryProtocol:  sdktranslator.FormatOpenAIDecisions.String(),
			Model:          "claude-mythos-5-2",
			ForcedProvider: "claude",
			Body:           []byte(`{"model":"claude-mythos-5-2","input":"hello"}`),
		})
		return errMsg
	}

	errMsg := execute("key-limited")
	if errMsg == nil || errMsg.StatusCode != http.StatusForbidden || ojson.Get(errMsg.Error.Error(), "error.code").String() != "model_not_allowed" {
		t.Fatalf("limited key error = %+v, want 403 model_not_allowed", errMsg)
	}
	if errMsg := execute("key-open"); errMsg != nil && errMsg.StatusCode == http.StatusForbidden {
		t.Fatalf("open key was refused: %+v", errMsg)
	}
}

func TestWriteModelListResponseHidesModelsExcludedForTheKey(t *testing.T) {
	handler := newClientKeyModelsHandler(t)
	list := func(key string, payload any) string {
		t.Helper()
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		if key != "" {
			ctx.Set("userApiKey", key)
		}
		handler.WriteModelListResponse(ctx, "openai", payload)
		if rec.Code != http.StatusOK {
			t.Fatalf("code = %d", rec.Code)
		}
		return rec.Body.String()
	}
	openAI := gin.H{"object": "list", "data": []map[string]any{{"id": "claude-mythos-5-2"}, {"id": "claude-opus-5-5"}, {"id": "claude-mythos-5-1"}}}
	gemini := gin.H{"models": []map[string]any{{"name": "models/claude-mythos-5-2"}, {"name": "models/claude-opus-5-5"}}}

	for _, payload := range []any{openAI, gemini} {
		body := list("key-limited", payload)
		if strings.Contains(body, "claude-mythos") || !strings.Contains(body, "claude-opus-5-5") {
			t.Fatalf("limited key list = %s", body)
		}
		for _, key := range []string{"key-open", ""} {
			if body := list(key, payload); !strings.Contains(body, "claude-mythos-5-2") {
				t.Fatalf("key %q lost the model: %s", key, body)
			}
		}
	}
}
