package executor

import (
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
)

// TestClaude56ModelsShare55Capabilities verifies that Opus 5.6 and Sonnet 5.6
// get the same request capabilities as their 5.5 predecessors, and that Sonnet
// 5.6 is not misclassified as Sonnet 5 by the "claude-sonnet-5-" prefix.
func TestClaude56ModelsShare55Capabilities(t *testing.T) {
	for _, model := range []string{
		"claude-opus-5-6",
		"claude-opus-5-6[1m]",
		"claude-sonnet-5-6",
		"claude-sonnet-5-6-20261201",
		"claude-sonnet-5-6[1m]",
		"anthropic/claude-sonnet-5.6",
	} {
		if isClaudeSonnet5Model(model) {
			t.Fatalf("isClaudeSonnet5Model(%q) = true, want false", model)
		}
		if !isClaudePreservedThinkingModel(model) {
			t.Fatalf("isClaudePreservedThinkingModel(%q) = false, want true", model)
		}
		if !claudeModelUsesProgressDisplay(model) {
			t.Fatalf("claudeModelUsesProgressDisplay(%q) = false, want true", model)
		}
		if !claudeModelHasPerTurnEffort(model) {
			t.Fatalf("claudeModelHasPerTurnEffort(%q) = false, want true", model)
		}
		betas := claudeCodeCLIBetas([]byte(`{"model":"`+model+`"}`), nil, false)
		for _, want := range []string{claudePerTurnControlBeta, claudeMidConvToolChangesBeta} {
			if !strings.Contains(betas, want) {
				t.Fatalf("claudeCodeCLIBetas for %s missing %s, got: %s", model, want, betas)
			}
		}
	}

	if claudeThinkingTypeAcceptsBlockBinding("claude-sonnet-5-6", "enabled") {
		t.Fatal("Sonnet 5.6 must accept block_binding only with adaptive thinking")
	}
	if !claudeThinkingTypeAcceptsBlockBinding("claude-opus-5-6", "enabled") {
		t.Fatal("Opus 5.6 must accept block_binding with enabled thinking")
	}
	if isClaudeOpus55Model("claude-opus-5-6") || isClaudeSonnet55Model("claude-sonnet-5-6") {
		t.Fatal("5.6 models must not match the 5.5 helpers")
	}
}

func TestClaude56ModelsInEmbeddedCatalog(t *testing.T) {
	for _, id := range []string{"claude-opus-5-6", "claude-sonnet-5-6"} {
		info := registry.LookupStaticModelInfo(id)
		if info == nil {
			t.Fatalf("embedded catalog missing %s", id)
		}
		if info.Thinking == nil || len(info.Thinking.Levels) == 0 {
			t.Fatalf("%s missing thinking levels", id)
		}
	}
	// Sonnet 5.6 thinking is always on, unlike Sonnet 5.5 (between_tools).
	sonnet := registry.LookupStaticModelInfo("claude-sonnet-5-6").Thinking
	if sonnet.ZeroAllowed || sonnet.DisableType != "" {
		t.Fatalf("claude-sonnet-5-6 must not allow disabling thinking, got zero_allowed=%v disable_type=%q", sonnet.ZeroAllowed, sonnet.DisableType)
	}
}
