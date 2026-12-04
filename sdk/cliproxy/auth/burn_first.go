package auth

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// MetadataBurnFirstUntil is the auth JSON field that temporarily puts a
// credential at the top of the queue. Its value is an RFC 3339 timestamp (or
// Unix seconds); while it lies in the future the credential outranks every
// configured priority and routing strategy, and established sessions move onto
// it. Once the timestamp passes, the credential returns to normal routing.
const MetadataBurnFirstUntil = "burn_first_until"

// burnFirstPriority is the effective priority of an active burn-first
// credential. It sits above any priority an operator would configure.
const burnFirstPriority = math.MaxInt32

// BurnFirstUntil returns the parsed burn_first_until deadline of auth, or false
// when the field is absent or invalid.
func BurnFirstUntil(auth *Auth) (time.Time, bool) {
	if auth == nil || auth.Metadata == nil {
		return time.Time{}, false
	}
	return ParseBurnFirstUntil(auth.Metadata[MetadataBurnFirstUntil])
}

// ParseBurnFirstUntil parses a burn_first_until value. Strings are RFC 3339
// timestamps or Unix seconds; numbers are Unix seconds.
func ParseBurnFirstUntil(raw any) (time.Time, bool) {
	switch value := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return time.Time{}, false
		}
		if parsed, errParse := time.Parse(time.RFC3339, trimmed); errParse == nil {
			return parsed, true
		}
		if sec, errParse := strconv.ParseInt(trimmed, 10, 64); errParse == nil && sec > 0 {
			return time.Unix(sec, 0), true
		}
	case float64:
		if value > 0 && !math.IsInf(value, 0) {
			return time.Unix(int64(value), 0), true
		}
	case int64:
		if value > 0 {
			return time.Unix(value, 0), true
		}
	case int:
		if value > 0 {
			return time.Unix(int64(value), 0), true
		}
	}
	return time.Time{}, false
}

// burnFirstActive reports whether auth is currently marked to burn first.
func burnFirstActive(auth *Auth, now time.Time) bool {
	until, ok := BurnFirstUntil(auth)
	return ok && now.Before(until)
}

// burnFirstTarget returns the burn-first credential an established session
// bound to bound should move to, or nil to keep the binding. Sessions already
// on a burn-first credential stay where they are.
func burnFirstTarget(candidates []*Auth, bound *Auth, now time.Time) *Auth {
	if bound == nil || burnFirstActive(bound, now) {
		return nil
	}
	for _, candidate := range candidates {
		if candidate != nil && candidate.ID != bound.ID && burnFirstActive(candidate, now) {
			return candidate
		}
	}
	return nil
}

// scheduleBurnFirstExpiry re-indexes auth in the scheduler when its burn-first
// window ends, because the scheduler caches each credential's priority.
func (m *Manager) scheduleBurnFirstExpiry(auth *Auth) {
	if m == nil || auth == nil || auth.ID == "" {
		return
	}
	until, ok := BurnFirstUntil(auth)
	if !ok {
		return
	}
	delay := time.Until(until)
	if delay <= 0 {
		return
	}
	m.burnFirstMu.Lock()
	defer m.burnFirstMu.Unlock()
	if m.burnFirstExpiry == nil {
		m.burnFirstExpiry = make(map[string]time.Time)
	}
	if scheduled, found := m.burnFirstExpiry[auth.ID]; found && scheduled.Equal(until) {
		return
	}
	m.burnFirstExpiry[auth.ID] = until
	authID := auth.ID
	time.AfterFunc(delay, func() {
		m.burnFirstMu.Lock()
		if scheduled, found := m.burnFirstExpiry[authID]; found && scheduled.Equal(until) {
			delete(m.burnFirstExpiry, authID)
		}
		m.burnFirstMu.Unlock()
		m.RefreshSchedulerEntry(authID)
	})
}
