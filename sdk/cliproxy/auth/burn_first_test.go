package auth

import (
	"context"
	"net/http"
	"testing"
	"time"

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
	if got := authPriority(active); got != burnFirstPriority {
		t.Fatalf("authPriority(active) = %d, want %d", got, burnFirstPriority)
	}
	if got := authPriority(expired); got != 5 {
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
