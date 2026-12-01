package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/interfaces"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/modelconfig"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/thinking"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

// clientKeyExcludedModels returns the lowercase model patterns the request's client key may
// not use (access.api-key-settings[].excluded-models).
func (h *BaseAPIHandler) clientKeyExcludedModels(ctx context.Context) []string {
	cfg := h.CurrentConfig()
	if cfg == nil || len(cfg.APIKeySettings) == 0 || ctx == nil {
		return nil
	}
	key := coreusage.APIKeyFromContext(ctx)
	if key == "" {
		return nil
	}
	var patterns []string
	for _, setting := range cfg.APIKeySettings {
		if strings.TrimSpace(setting.Key) != key {
			continue
		}
		for _, pattern := range setting.ExcludedModels {
			if pattern = strings.ToLower(strings.TrimSpace(pattern)); pattern != "" {
				patterns = append(patterns, pattern)
			}
		}
	}
	return patterns
}

// modelExcludedByPatterns matches a model ID, its form without a thinking suffix, and for
// prefixed or namespaced IDs ("team/claude-x", "models/gemini-x") the part after the last "/".
func modelExcludedByPatterns(patterns []string, model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	if model == "" || len(patterns) == 0 {
		return false
	}
	candidates := []string{model}
	if base := strings.ToLower(strings.TrimSpace(thinking.ParseSuffix(model).ModelName)); base != "" && base != model {
		candidates = append(candidates, base)
	}
	for _, candidate := range candidates {
		if index := strings.LastIndex(candidate, "/"); index >= 0 && index+1 < len(candidate) {
			candidates = append(candidates, candidate[index+1:])
		}
	}
	for _, pattern := range patterns {
		for _, candidate := range candidates {
			if modelconfig.MatchExcludedModelPattern(pattern, candidate) {
				return true
			}
		}
	}
	return false
}

// clientKeyModelError refuses a model the request's client key excludes, before any
// credential is tried. Every name the request resolved through is checked, so aliases and
// model routing cannot reach an excluded model.
func (h *BaseAPIHandler) clientKeyModelError(ctx context.Context, models ...string) *interfaces.ErrorMessage {
	patterns := h.clientKeyExcludedModels(ctx)
	if len(patterns) == 0 {
		return nil
	}
	for _, model := range models {
		if !modelExcludedByPatterns(patterns, model) {
			continue
		}
		doc := ojson.NewDocString(`{"error":{"message":"","type":"permission_error","code":"model_not_allowed","param":"model"}}`)
		// The model name is client supplied, so it is set as a JSON value, never formatted in.
		_ = doc.Set("error.message", "model "+strings.TrimSpace(model)+" is not available for this API key")
		return &interfaces.ErrorMessage{StatusCode: http.StatusForbidden, Error: errors.New(doc.String())}
	}
	return nil
}

// filterModelListForClientKey drops the models the request's client key excludes from a
// model list body (the "data" or "models" array, by "id", "name" or "slug").
func (h *BaseAPIHandler) filterModelListForClientKey(c *gin.Context, body []byte) []byte {
	if c == nil || c.Request == nil {
		return body
	}
	ctx := c.Request.Context()
	if key, exists := c.Get("userApiKey"); exists {
		if text, ok := key.(string); ok && coreusage.APIKeyFromContext(ctx) == "" {
			ctx = coreusage.WithAPIKey(ctx, text)
		}
	}
	patterns := h.clientKeyExcludedModels(ctx)
	if len(patterns) == 0 || !ojson.ValidBytes(body) {
		return body
	}
	doc := ojson.NewDoc(body)
	changed := false
	for _, listKey := range []string{"data", "models"} {
		list := doc.Get(listKey)
		if !list.IsArray() {
			continue
		}
		items := list.Array()
		for index := len(items) - 1; index >= 0; index-- {
			for _, field := range []string{"id", "name", "slug"} {
				if modelExcludedByPatterns(patterns, items[index].Get(field).String()) {
					if errDelete := doc.Delete(listKey + "." + strconv.Itoa(index)); errDelete == nil {
						changed = true
					}
					break
				}
			}
		}
	}
	if !changed {
		return body
	}
	return doc.Bytes()
}
