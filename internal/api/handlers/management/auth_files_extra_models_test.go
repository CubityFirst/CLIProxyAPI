package management

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func newExtraModelsPatchTestHandler(t *testing.T) (*Handler, *coreauth.Manager, *coreauth.Auth) {
	t.Helper()
	manager := coreauth.NewManager(nil, nil, nil)
	record := &coreauth.Auth{
		ID: "credential.json", FileName: "credential.json", Provider: "claude",
		Attributes: map[string]string{"auth_kind": "oauth"},
		Metadata:   map[string]any{"type": "claude", coreauth.ExtraModelsMetadataKey: []any{"claude-old"}},
	}
	coreauth.SetExtraModelsAttribute(record, []coreauth.ExtraModel{{Name: "claude-old"}})
	if _, err := manager.Register(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	return NewHandlerWithoutConfigFilePath(&config.Config{}, manager), manager, record
}

func TestPatchAuthFileFieldsExtraModels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name   string
		fields string
		want   []coreauth.ExtraModel
	}{
		{"set", `"extra_models":["claude-mythos-5-2",{"name":"claude-mythos-5-1","like":"claude-fable-5-1"}]`,
			[]coreauth.ExtraModel{{Name: "claude-mythos-5-2"}, {Name: "claude-mythos-5-1", Like: "claude-fable-5-1"}}},
		{"empty clears", `"extra_models":[]`, nil},
		{"null clears", `"extra_models":null`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, manager, record := newExtraModelsPatchTestHandler(t)
			hookCalled := false
			h.postAuthPersistHook = func(context.Context, *coreauth.Auth) error { hookCalled = true; return nil }
			rec := patchExcludedModelsFields(h, tt.fields)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			updated, ok := manager.GetByID(record.ID)
			if !ok {
				t.Fatal("updated auth missing")
			}
			if got := coreauth.ExtraModelsFromAttributes(updated.Attributes); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("registered extra models = %+v, want %+v", got, tt.want)
			}
			if _, exists := updated.Metadata[coreauth.ExtraModelsMetadataKey]; exists == (tt.want == nil) {
				t.Fatalf("auth file extra_models present = %v, want %v", exists, tt.want != nil)
			}
			if !hookCalled {
				t.Error("post-persist hook not called")
			}
		})
	}
}

func TestPatchAuthFileFieldsRejectsInvalidExtraModels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, fields := range []string{
		`"extra_models":"claude-mythos-5-2"`,
		`"extra_models":{"name":"claude-mythos-5-2"}`,
		`"extra_models":["claude-mythos-5-2",42]`,
		`"extra_models":[{"like":"claude-fable-5-2"}]`,
		`"extra_models":[{"name":"claude-mythos-5-2","like":1}]`,
		`"extra_models.0":"claude-mythos-5-2"`,
	} {
		t.Run(fields, func(t *testing.T) {
			h, manager, record := newExtraModelsPatchTestHandler(t)
			before, _ := manager.GetByID(record.ID)
			h.postAuthPersistHook = func(context.Context, *coreauth.Auth) error {
				t.Error("post-persist hook called for rejected patch")
				return nil
			}
			rec := patchExcludedModelsFields(h, fields)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d: %s, want 400", rec.Code, rec.Body.String())
			}
			after, _ := manager.GetByID(record.ID)
			if !reflect.DeepEqual(after.Attributes, before.Attributes) || !reflect.DeepEqual(after.Metadata, before.Metadata) {
				t.Fatalf("auth changed after rejected patch: before=%+v/%+v after=%+v/%+v", before.Attributes, before.Metadata, after.Attributes, after.Metadata)
			}
		})
	}
}
