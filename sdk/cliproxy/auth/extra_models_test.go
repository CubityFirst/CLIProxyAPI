package auth

import (
	"reflect"
	"strings"
	"testing"
)

func TestExtraModelsFromMetadata(t *testing.T) {
	got, err := ExtraModelsFromMetadata(map[string]any{
		ExtraModelsMetadataKey: []any{
			" claude-mythos-5-2 ",
			map[string]any{"name": "CLAUDE-MYTHOS-5-2", "like": "claude-fable-5-2"},
			map[string]any{"name": "claude-mythos-5-1", "like": " claude-fable-5-1 ", "display_name": " Mythos 5.1 "},
			map[string]any{"name": "same-as-template", "like": "SAME-AS-TEMPLATE"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []ExtraModel{
		{Name: "claude-mythos-5-2"},
		{Name: "claude-mythos-5-1", Like: "claude-fable-5-1", DisplayName: "Mythos 5.1"},
		{Name: "same-as-template"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extra models = %+v, want %+v", got, want)
	}
}

func TestExtraModelsFromMetadataReportsInvalidEntries(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value any
		keep  []ExtraModel
	}{
		{"not an array", "claude-mythos-5-2", nil},
		{"object", map[string]any{"name": "claude-mythos-5-2"}, nil},
		{"number entry", []any{"claude-mythos-5-2", 42}, []ExtraModel{{Name: "claude-mythos-5-2"}}},
		{"blank name", []any{" "}, nil},
		{"missing name", []any{map[string]any{"like": "claude-fable-5-2"}}, nil},
		{"non-string like", []any{map[string]any{"name": "claude-mythos-5-2", "like": true}}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ExtraModelsFromMetadata(map[string]any{ExtraModelsMetadataKey: tt.value})
			if err == nil || !strings.Contains(err.Error(), ExtraModelsMetadataKey) {
				t.Fatalf("error = %v, want an extra_models validation error", err)
			}
			if !reflect.DeepEqual(got, tt.keep) {
				t.Fatalf("kept = %+v, want %+v", got, tt.keep)
			}
		})
	}
}

func TestExtraModelsFromMetadataAbsentOrNull(t *testing.T) {
	for _, metadata := range []map[string]any{nil, {}, {ExtraModelsMetadataKey: nil}, {ExtraModelsMetadataKey: []any{}}} {
		got, err := ExtraModelsFromMetadata(metadata)
		if err != nil || got != nil {
			t.Fatalf("ExtraModelsFromMetadata(%v) = %+v, %v; want nil, nil", metadata, got, err)
		}
	}
}

func TestExtraModelsAttributeRoundTrip(t *testing.T) {
	auth := &Auth{}
	models := []ExtraModel{{Name: "claude-mythos-5-2", Like: "claude-fable-5-2"}}
	SetExtraModelsAttribute(auth, models)
	if got := ExtraModelsFromAttributes(auth.Attributes); !reflect.DeepEqual(got, models) {
		t.Fatalf("round trip = %+v, want %+v", got, models)
	}
	SetExtraModelsAttribute(auth, nil)
	if _, exists := auth.Attributes[extraModelsAttributeKey]; exists {
		t.Fatal("clearing extra models left the attribute behind")
	}
}
