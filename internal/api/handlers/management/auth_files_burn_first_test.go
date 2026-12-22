package management

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestPatchAuthFileFields_BurnFirstUntil(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "")

	manager := coreauth.NewManager(&memoryAuthStore{}, nil, nil)
	record := &coreauth.Auth{
		ID:         "burn.json",
		FileName:   "burn.json",
		Provider:   "claude",
		Attributes: map[string]string{"path": "/tmp/burn.json"},
		Metadata:   map[string]any{"type": "claude"},
	}
	if _, errRegister := manager.Register(context.Background(), record); errRegister != nil {
		t.Fatalf("register: %v", errRegister)
	}
	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, manager)

	patch := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPatch, "/v8/management/credentials/fields", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		ctx.Request = req
		h.PatchAuthFileFields(ctx)
		return rec
	}
	current := func() any {
		t.Helper()
		updated, ok := manager.GetByID("burn.json")
		if !ok {
			t.Fatal("auth missing after patch")
		}
		return updated.Metadata[coreauth.MetadataBurnFirstUntil]
	}

	if rec := patch(`{"name":"burn.json","burn_first_until":"2026-12-09T19:00:00-05:00"}`); rec.Code != http.StatusOK {
		t.Fatalf("set: status %d body %s", rec.Code, rec.Body.String())
	}
	if got := current(); got != "2026-12-09T19:00:00-05:00" {
		t.Fatalf("burn_first_until = %#v, want the normalized timestamp", got)
	}

	for _, invalid := range []string{`"next monday"`, `1796860800`, `true`, `{"a":1}`} {
		if rec := patch(`{"name":"burn.json","burn_first_until":` + invalid + `}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid %s: status %d, want 400", invalid, rec.Code)
		}
	}
	if rec := patch(`{"name":"burn.json","burn_first_until.x":"2026-12-10T00:00:00Z"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("nested field: status %d, want 400", rec.Code)
	}

	if rec := patch(`{"name":"burn.json","burn_first_until":null}`); rec.Code != http.StatusOK {
		t.Fatalf("clear: status %d body %s", rec.Code, rec.Body.String())
	}
	if got := current(); got != nil {
		t.Fatalf("burn_first_until = %#v after clear, want absent", got)
	}
}

func TestPatchAuthFileFields_BurnFirstModels(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "")

	manager := coreauth.NewManager(&memoryAuthStore{}, nil, nil)
	record := &coreauth.Auth{
		ID:         "burn-models.json",
		FileName:   "burn-models.json",
		Provider:   "claude",
		Attributes: map[string]string{"path": "/tmp/burn-models.json"},
		Metadata:   map[string]any{"type": "claude"},
	}
	if _, errRegister := manager.Register(context.Background(), record); errRegister != nil {
		t.Fatalf("register: %v", errRegister)
	}
	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, manager)
	patch := func(fields string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPatch, "/v8/management/credentials/fields", strings.NewReader(`{"name":"burn-models.json",`+fields+`}`))
		req.Header.Set("Content-Type", "application/json")
		ctx.Request = req
		h.PatchAuthFileFields(ctx)
		return rec.Code
	}
	current := func() []string {
		t.Helper()
		updated, ok := manager.GetByID("burn-models.json")
		if !ok {
			t.Fatal("auth missing after patch")
		}
		return coreauth.BurnFirstModels(updated)
	}

	if code := patch(`"burn_first_until":"2026-12-10T00:00:00Z","burn_first_models":[" claude-fable-5-2 ","claude-fable-5-2"]`); code != http.StatusOK {
		t.Fatalf("set: status %d", code)
	}
	if got := current(); len(got) != 1 || got[0] != "claude-fable-5-2" {
		t.Fatalf("burn_first_models = %v, want the normalized list", got)
	}
	for _, invalid := range []string{`"burn_first_models":"claude-fable-5-2"`, `"burn_first_models":[1]`, `"burn_first_models":[""]`, `"burn_first_models.x":[]`} {
		if code := patch(invalid); code != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400", invalid, code)
		}
	}
	for _, clear := range []string{`null`, `[]`} {
		if code := patch(`"burn_first_models":["claude-fable-5-2"]`); code != http.StatusOK {
			t.Fatalf("reset: status %d", code)
		}
		if code := patch(`"burn_first_models":` + clear); code != http.StatusOK {
			t.Fatalf("clear %s: status %d", clear, code)
		}
		updated, _ := manager.GetByID("burn-models.json")
		if _, exists := updated.Metadata[coreauth.MetadataBurnFirstModels]; exists {
			t.Fatalf("burn_first_models still present after %s", clear)
		}
	}
}
