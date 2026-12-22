package auth

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func withBurnFirstUntil(auth *Auth, until time.Time) *Auth {
	if auth.Metadata == nil {
		auth.Metadata = make(map[string]any)
	}
	auth.Metadata[MetadataBurnFirstUntil] = until.Format(time.RFC3339)
	return auth
}

func TestParseBurnFirstUntil(t *testing.T) {
	want := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for _, raw := range []any{"2026-12-10T00:00:00Z", " 2026-12-09T19:00:00-05:00 ", "1796860800", float64(1796860800), int64(1796860800)} {
		got, ok := ParseBurnFirstUntil(raw)
		if !ok || !got.Equal(want) {
			t.Fatalf("ParseBurnFirstUntil(%#v) = %v, %v; want %v", raw, got, ok, want)
		}
	}
	for _, raw := range []any{nil, "", "next monday", "2026-12-10", float64(0), true} {
		if got, ok := ParseBurnFirstUntil(raw); ok {
			t.Fatalf("ParseBurnFirstUntil(%#v) = %v, want invalid", raw, got)
		}
	}
}

func TestAuthPriorityBurnFirst(t *testing.T) {
	now := time.Now()
	active := withBurnFirstUntil(&Auth{ID: "active", Attributes: map[string]string{"priority": "5"}}, now.Add(time.Hour))
	expired := withBurnFirstUntil(&Auth{ID: "expired", Attributes: map[string]string{"priority": "5"}}, now.Add(-time.Hour))
	if got := authPriority(active, "any-model"); got != burnFirstPriority {
		t.Fatalf("authPriority(active) = %d, want %d", got, burnFirstPriority)
	}
	if got := authPriority(expired, "any-model"); got != 5 {
		t.Fatalf("authPriority(expired) = %d, want configured priority 5", got)
	}
}

func TestSoonestResetPrefersBurnFirstOverPriorityAndReset(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	soonest := soonestResetOAuth("soonest", now.Add(time.Hour), time.Time{})
	highPriority := soonestResetOAuth("high-priority", now.Add(2*day), time.Time{})
	highPriority.Attributes["priority"] = "100"
	burn := withBurnFirstUntil(soonestResetOAuth("burn", now.Add(6*day), time.Time{}), now.Add(day))

	got, errPick := (&SoonestResetSelector{}).Pick(context.Background(), "claude", "claude-fable-5-2", cliproxyexecutor.Options{}, []*Auth{soonest, highPriority, burn})
	if errPick != nil || got == nil || got.ID != "burn" {
		t.Fatalf("Pick() = %v, %v; want burn", got, errPick)
	}

	// Once the deadline passes the credential is routed normally again.
	withBurnFirstUntil(burn, now.Add(-time.Minute))
	got, errPick = (&SoonestResetSelector{}).Pick(context.Background(), "claude", "claude-fable-5-2", cliproxyexecutor.Options{}, []*Auth{soonest, highPriority, burn})
	if errPick != nil || got == nil || got.ID != "high-priority" {
		t.Fatalf("Pick() after expiry = %v, %v; want high-priority", got, errPick)
	}
}

func TestSchedulerPrefersBurnFirstAndDropsItOnReindex(t *testing.T) {
	t.Parallel()

	now := time.Now()
	burn := withBurnFirstUntil(&Auth{ID: "burn", Provider: "gemini"}, now.Add(time.Hour))
	scheduler := newSchedulerForTest(
		&RoundRobinSelector{},
		&Auth{ID: "high", Provider: "gemini", Attributes: map[string]string{"priority": "10"}},
		burn,
	)
	for index := 0; index < 3; index++ {
		got, errPick := scheduler.pickSingle(context.Background(), "gemini", "", cliproxyexecutor.Options{}, nil)
		if errPick != nil || got == nil || got.ID != "burn" {
			t.Fatalf("pickSingle() #%d = %v, %v; want burn", index, got, errPick)
		}
	}

	// The expiry timer re-indexes the credential; its priority then falls back.
	scheduler.upsertAuth(withBurnFirstUntil(burn.Clone(), now.Add(-time.Minute)))
	got, errPick := scheduler.pickSingle(context.Background(), "gemini", "", cliproxyexecutor.Options{}, nil)
	if errPick != nil || got == nil || got.ID != "high" {
		t.Fatalf("pickSingle() after expiry = %v, %v; want high", got, errPick)
	}
}

func TestSessionAffinityMovesBoundSessionToBurnFirst(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	opts := cliproxyexecutor.Options{Headers: http.Header{"X-Claude-Code-Session-Id": []string{"claude-session"}}}

	pick := func(selector *SessionAffinitySelector, auths ...*Auth) string {
		t.Helper()
		got, err := selector.Pick(context.Background(), "claude", "claude-fable-5-2", opts, auths)
		if err != nil || got == nil {
			t.Fatalf("Pick() = %v, %v", got, err)
		}
		return got.ID
	}

	for _, tc := range []struct {
		name  string
		never []string
		want  string
	}{
		{name: "moves", want: "burn"},
		{name: "never rebind keeps the session", never: []string{"claude-fable-5-2"}, want: "bound"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bound := soonestResetOAuth("bound", now.Add(time.Hour), time.Time{})
			// The burn-first credential also wins over an expiring-quota move.
			expiring := soonestResetOAuth("expiring", now.Add(20*time.Minute), time.Time{})
			burn := withBurnFirstUntil(soonestResetOAuth("burn", now.Add(6*day), time.Time{}), now.Add(day))
			selector := NewSessionAffinitySelectorWithConfig(SessionAffinityConfig{
				Fallback:       &SoonestResetSelector{},
				ExpiringWindow: 24 * time.Hour,
				RebindOnModels: tc.never,
			})
			// The burn-first credential is unavailable when the session starts.
			if got := pick(selector, bound); got != "bound" {
				t.Fatalf("first pick = %q, want bound", got)
			}
			for i := 0; i < 3; i++ {
				if got := pick(selector, bound, expiring, burn); got != tc.want {
					t.Fatalf("pick %d = %q, want %q", i, got, tc.want)
				}
			}
		})
	}
}

func TestManagerSchedulesBurnFirstExpiry(t *testing.T) {
	ctx := context.Background()
	manager := NewManager(nil, &RoundRobinSelector{}, nil)
	until := time.Now().Add(48 * time.Hour).Truncate(time.Second)

	active := withBurnFirstUntil(&Auth{ID: "active", Provider: "claude"}, until)
	expired := withBurnFirstUntil(&Auth{ID: "expired", Provider: "claude"}, time.Now().Add(-time.Hour))
	plain := &Auth{ID: "plain", Provider: "claude"}
	for _, auth := range []*Auth{active, expired, plain} {
		if _, errRegister := manager.Register(ctx, auth); errRegister != nil {
			t.Fatalf("register %s: %v", auth.ID, errRegister)
		}
	}

	manager.burnFirstMu.Lock()
	defer manager.burnFirstMu.Unlock()
	if len(manager.burnFirstExpiry) != 1 || !manager.burnFirstExpiry["active"].Equal(until) {
		t.Fatalf("burnFirstExpiry = %v, want only active at %v", manager.burnFirstExpiry, until)
	}
}

func withBurnFirstModels(auth *Auth, until time.Time, models ...any) *Auth {
	withBurnFirstUntil(auth, until).Metadata[MetadataBurnFirstModels] = models
	return auth
}

func TestParseBurnFirstModels(t *testing.T) {
	got, errParse := ParseBurnFirstModels([]any{" claude-fable-5-2 ", "Claude-Fable-5-2", "claude-opus-5-6"})
	if errParse != nil || !slices.Equal(got, []string{"claude-fable-5-2", "claude-opus-5-6"}) {
		t.Fatalf("ParseBurnFirstModels() = %v, %v", got, errParse)
	}
	for _, raw := range []any{nil, []any{}, []string{}} {
		if models, errEmpty := ParseBurnFirstModels(raw); errEmpty != nil || models != nil {
			t.Fatalf("ParseBurnFirstModels(%#v) = %v, %v; want no limit", raw, models, errEmpty)
		}
	}
	for _, raw := range []any{"claude-fable-5-2", []any{""}, []any{"claude-fable-5-2", 1}, map[string]any{}} {
		if models, errInvalid := ParseBurnFirstModels(raw); errInvalid == nil {
			t.Fatalf("ParseBurnFirstModels(%#v) = %v, want an error", raw, models)
		}
	}
}

func TestAuthPriorityBurnFirstModels(t *testing.T) {
	now := time.Now()
	newAuth := func(until time.Time, models ...any) *Auth {
		return withBurnFirstModels(&Auth{ID: "a", Attributes: map[string]string{"priority": "5"}}, until, models...)
	}
	malformed := newAuth(now.Add(time.Hour))
	malformed.Metadata[MetadataBurnFirstModels] = "claude-fable-5-2"
	for _, tc := range []struct {
		name  string
		auth  *Auth
		model string
		want  int
	}{
		{"listed model", newAuth(now.Add(time.Hour), "claude-fable-5-2"), "claude-fable-5-2", burnFirstPriority},
		{"case and thinking suffix", newAuth(now.Add(time.Hour), "Claude-Fable-5-2"), "claude-fable-5-2(high)", burnFirstPriority},
		{"other model", newAuth(now.Add(time.Hour), "claude-fable-5-2"), "claude-opus-5-6", 5},
		{"unknown model", newAuth(now.Add(time.Hour), "claude-fable-5-2"), "", 5},
		{"empty list covers every model", newAuth(now.Add(time.Hour)), "claude-opus-5-6", burnFirstPriority},
		{"expired", newAuth(now.Add(-time.Hour), "claude-fable-5-2"), "claude-fable-5-2", 5},
		{"malformed list does not widen", malformed, "claude-fable-5-2", 5},
	} {
		if got := authPriority(tc.auth, tc.model); got != tc.want {
			t.Errorf("%s: authPriority() = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Every routing strategy must send only the listed models to the burn-first
// credential through the manager, which validates candidates before the
// built-in selectors see them, with and without session affinity.
func TestManagerBurnFirstModelsAcrossStrategies(t *testing.T) {
	const burnModel, otherModel = "burn-models-listed", "burn-models-other"
	now := time.Now()
	for _, tc := range []struct {
		name     string
		selector func() Selector
	}{
		{"round-robin", func() Selector { return &RoundRobinSelector{} }},
		{"weighted-round-robin", func() Selector { return &WeightedRoundRobinSelector{} }},
		{"fill-first", func() Selector { return &FillFirstSelector{} }},
		{"soonest-reset", func() Selector { return &SoonestResetSelector{} }},
	} {
		for _, affinity := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/affinity=%v", tc.name, affinity), func(t *testing.T) {
				selector := tc.selector()
				if affinity {
					sessionSelector := NewSessionAffinitySelectorWithConfig(SessionAffinityConfig{Fallback: selector})
					t.Cleanup(sessionSelector.Stop)
					selector = sessionSelector
				}
				manager := NewManager(nil, selector, nil)
				manager.RegisterExecutor(schedulerTestExecutor{provider: "claude"})
				high := soonestResetOAuth("burn-models-high-"+t.Name(), now.Add(time.Hour), time.Time{})
				high.Attributes["priority"] = "10"
				burn := withBurnFirstModels(soonestResetOAuth("burn-models-burn-"+t.Name(), now.Add(100*time.Hour), time.Time{}), now.Add(time.Hour), burnModel)
				for _, auth := range []*Auth{high, burn} {
					registry.GetGlobalRegistry().RegisterClient(auth.ID, "claude", []*registry.ModelInfo{{ID: burnModel}, {ID: otherModel}})
					t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(auth.ID) })
					if _, errRegister := manager.Register(context.Background(), auth); errRegister != nil {
						t.Fatalf("register %s: %v", auth.ID, errRegister)
					}
				}
				for index := 0; index < 3; index++ {
					for model, want := range map[string]string{burnModel: burn.ID, otherModel: high.ID} {
						opts := cliproxyexecutor.Options{Headers: http.Header{"X-Session-Id": []string{fmt.Sprintf("s%d", index)}}}
						single, _, errPick := manager.pickNext(context.Background(), "claude", model, opts, nil)
						if errPick != nil || single == nil || single.ID != want {
							t.Fatalf("pickNext(%s) #%d = %v, %v; want %s", model, index, single, errPick, want)
						}
						mixed, _, _, errMixed := manager.pickNextMixed(context.Background(), []string{"claude"}, model, opts, nil)
						if errMixed != nil || mixed == nil || mixed.ID != want {
							t.Fatalf("pickNextMixed(%s) #%d = %v, %v; want %s", model, index, mixed, errMixed, want)
						}
					}
				}
			})
		}
	}
}

func TestSessionAffinityMovesOnlyBurnFirstModels(t *testing.T) {
	now := time.Now()
	opts := cliproxyexecutor.Options{Headers: http.Header{"X-Claude-Code-Session-Id": []string{"claude-session"}}}
	for model, want := range map[string]string{"claude-fable-5-2": "burn", "claude-opus-5-6": "bound"} {
		selector := NewSessionAffinitySelectorWithConfig(SessionAffinityConfig{Fallback: &SoonestResetSelector{}})
		t.Cleanup(selector.Stop)
		bound := soonestResetOAuth("bound", now.Add(time.Hour), time.Time{})
		burn := withBurnFirstModels(soonestResetOAuth("burn", now.Add(100*time.Hour), time.Time{}), now.Add(time.Hour), "claude-fable-5-2")
		if got, errPick := selector.Pick(context.Background(), "claude", model, opts, []*Auth{bound}); errPick != nil || got.ID != "bound" {
			t.Fatalf("%s: first pick = %v, %v", model, got, errPick)
		}
		got, errPick := selector.Pick(context.Background(), "claude", model, opts, []*Auth{bound, burn})
		if errPick != nil || got.ID != want {
			t.Fatalf("%s: pick = %v, %v; want %s", model, got, errPick, want)
		}
	}
}

// Credentials that burn the same model share one tier, so their configured
// priorities must not decide between them once the manager hands the validated
// candidates to a built-in selector without the model name.
func TestBurnFirstModelsShareOneTierInBuiltInSelector(t *testing.T) {
	const model = "burn-models-tier"
	until := time.Now().Add(time.Hour)
	manager := NewManager(nil, &FillFirstSelector{}, nil)
	manager.RegisterExecutor(schedulerTestExecutor{provider: "claude"})
	first := withBurnFirstModels(&Auth{ID: "burn-tier-a", Provider: "claude"}, until, model)
	second := withBurnFirstModels(&Auth{ID: "burn-tier-b", Provider: "claude", Attributes: map[string]string{"priority": "20"}}, until, model)
	for _, auth := range []*Auth{first, second} {
		registry.GetGlobalRegistry().RegisterClient(auth.ID, "claude", []*registry.ModelInfo{{ID: model}})
		t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(auth.ID) })
		if _, errRegister := manager.Register(context.Background(), auth); errRegister != nil {
			t.Fatalf("register %s: %v", auth.ID, errRegister)
		}
	}
	got, _, errPick := manager.pickNextLegacy(context.Background(), "claude", model, cliproxyexecutor.Options{}, nil)
	if errPick != nil || got == nil || got.ID != first.ID {
		t.Fatalf("pickNextLegacy() = %v, %v; want %s", got, errPick, first.ID)
	}
}
