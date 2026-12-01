package auth

import (
	"fmt"
	"strings"

	"github.com/MoeForge/moego/json"
)

// ExtraModelsMetadataKey is the credential metadata key that lists models an
// account serves beyond its provider's catalog, such as a model only some
// accounts have access to.
const ExtraModelsMetadataKey = "extra_models"

const extraModelsAttributeKey = "extra_models"

// ExtraModel is one model an account serves beyond its provider's catalog.
type ExtraModel struct {
	// Name is the model ID clients request and the proxy sends upstream.
	Name string `json:"name"`
	// Like names a catalog model whose metadata (thinking levels, context
	// window, modalities) this model copies, so requests are shaped the same
	// way. Without it a catalog entry with the same name is used, if any.
	Like string `json:"like,omitempty"`
	// DisplayName overrides the name shown in model lists.
	DisplayName string `json:"display_name,omitempty"`
}

// ExtraModelsFromMetadata reads "extra_models" from credential metadata. Each
// entry is a model ID or an object with "name" and the optional "like" and
// "display_name". Values are trimmed and entries de-duplicated by name. Invalid
// entries are skipped and reported in the error, so lenient readers can keep the
// usable entries while write paths reject the value.
func ExtraModelsFromMetadata(metadata map[string]any) ([]ExtraModel, error) {
	raw, ok := metadata[ExtraModelsMetadataKey]
	if !ok || raw == nil {
		return nil, nil
	}
	var items []any
	switch v := raw.(type) {
	case []any:
		items = v
	case []string:
		items = make([]any, 0, len(v))
		for _, item := range v {
			items = append(items, item)
		}
	default:
		return nil, fmt.Errorf("metadata %s must be an array, got %T", ExtraModelsMetadataKey, raw)
	}
	var errInvalid error
	out := make([]ExtraModel, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for index, item := range items {
		model, okModel := extraModelFromValue(item)
		if !okModel {
			if errInvalid == nil {
				errInvalid = fmt.Errorf("metadata %s[%d] must be a model name or an object with a string name", ExtraModelsMetadataKey, index)
			}
			continue
		}
		key := strings.ToLower(model.Name)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, model)
	}
	if len(out) == 0 {
		return nil, errInvalid
	}
	return out, errInvalid
}

func extraModelFromValue(value any) (ExtraModel, bool) {
	var model ExtraModel
	switch v := value.(type) {
	case string:
		model.Name = v
	case map[string]any:
		fields := []struct {
			key    string
			target *string
		}{
			{"name", &model.Name},
			{"like", &model.Like},
			{"display_name", &model.DisplayName},
		}
		for _, field := range fields {
			raw, present := v[field.key]
			if !present || raw == nil {
				continue
			}
			text, okText := raw.(string)
			if !okText {
				return ExtraModel{}, false
			}
			*field.target = text
		}
	default:
		return ExtraModel{}, false
	}
	model.Name = strings.TrimSpace(model.Name)
	model.Like = strings.TrimSpace(model.Like)
	model.DisplayName = strings.TrimSpace(model.DisplayName)
	if model.Name == "" {
		return ExtraModel{}, false
	}
	if strings.EqualFold(model.Like, model.Name) {
		model.Like = ""
	}
	return model, true
}

// SetExtraModelsAttribute stores an account's extra models on its attributes,
// which feed model registration, and removes the attribute when there are none.
func SetExtraModelsAttribute(auth *Auth, models []ExtraModel) {
	if auth == nil {
		return
	}
	if len(models) == 0 {
		delete(auth.Attributes, extraModelsAttributeKey)
		return
	}
	data, errMarshal := json.Marshal(models)
	if errMarshal != nil {
		return
	}
	if auth.Attributes == nil {
		auth.Attributes = make(map[string]string)
	}
	auth.Attributes[extraModelsAttributeKey] = string(data)
}

// ExtraModelsFromAttributes returns the extra models stored by SetExtraModelsAttribute.
func ExtraModelsFromAttributes(attributes map[string]string) []ExtraModel {
	raw := strings.TrimSpace(attributes[extraModelsAttributeKey])
	if raw == "" {
		return nil
	}
	var models []ExtraModel
	if errUnmarshal := json.Unmarshal([]byte(raw), &models); errUnmarshal != nil {
		return nil
	}
	return models
}
