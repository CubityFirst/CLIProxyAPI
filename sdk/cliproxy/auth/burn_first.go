package auth

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	baseauth "github.com/router-for-me/CLIProxyAPI/v8/internal/auth"
)

// MetadataBurnFirstUntil is the auth JSON field that temporarily puts a
// credential at the top of the queue. Its value is an RFC 3339 timestamp (or
// Unix seconds); while it lies in the future the credential outranks every
// configured priority and routing strategy, and established sessions move onto
// it. Once the timestamp passes, the credential returns to normal routing.
const MetadataBurnFirstUntil = "burn_first_until"

// MetadataBurnFirstModels is the auth JSON field that limits burn-first to the
// listed client-visible model IDs. Without it (or with an empty list) the
// credential burns first for every model it serves. Matching ignores case and
// thinking suffixes. It has no effect without MetadataBurnFirstUntil.
const MetadataBurnFirstModels = "burn_first_models"

// burnFirstPriority is the effective priority of an active burn-first
// credential. It sits above any priority an operator would configure.
const burnFirstPriority = math.MaxInt32

var errInvalidBurnFirstModels = errors.New("burn_first_models must be an array of model names")

// BurnFirstUntil returns the parsed burn_first_until deadline of auth, or false
// when the field is absent or invalid.
func BurnFirstUntil(auth *Auth) (time.Time, bool) {
	return ParseBurnFirstUntil(burnFirstMetadataValue(auth, MetadataBurnFirstUntil))
}

// burnFirstMetadataValue reads one metadata field under the shared metadata lock,
// because Claude identity updates write to the same map while requests are routed.
func burnFirstMetadataValue(auth *Auth, key string) any {
	if auth == nil {
		return nil
	}
	baseauth.MetadataMu.RLock()
	defer baseauth.MetadataMu.RUnlock()
	return auth.Metadata[key]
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

// BurnFirstModels returns the models auth burns first for, or nil when
// burn-first is not limited to specific models.
func BurnFirstModels(auth *Auth) []string {
	models, _ := ParseBurnFirstModels(burnFirstMetadataValue(auth, MetadataBurnFirstModels))
	return models
}

// ParseBurnFirstModels parses a burn_first_models value into trimmed model IDs,
// de-duplicated without regard to case. An absent or empty list returns nil.
func ParseBurnFirstModels(raw any) ([]string, error) {
	var items []any
	switch value := raw.(type) {
	case nil:
		return nil, nil
	case []any:
		items = value
	case []string:
		for _, item := range value {
			items = append(items, item)
		}
	default:
		return nil, errInvalidBurnFirstModels
	}
	var models []string
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		model, okString := item.(string)
		model = strings.TrimSpace(model)
		if !okString || model == "" {
			return nil, errInvalidBurnFirstModels
		}
		key := strings.ToLower(model)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		models = append(models, model)
	}
	return models, nil
}

// burnFirstActive reports whether auth currently burns first for model. A
// malformed model list disables burn-first instead of widening it to every model.
func burnFirstActive(auth *Auth, model string, now time.Time) bool {
	until, ok := BurnFirstUntil(auth)
	if !ok || !now.Before(until) {
		return false
	}
	models, errModels := ParseBurnFirstModels(burnFirstMetadataValue(auth, MetadataBurnFirstModels))
	if errModels != nil {
		return false
	}
	return len(models) == 0 || slices.ContainsFunc(models, func(candidate string) bool {
		return sameCanonicalModelKey(candidate, model)
	})
}

type priorityModelKey struct{}

// priorityModel returns the client-requested model used to rank credentials. The
// manager passes built-in selectors an empty model once candidates are validated,
// so it carries the requested one in ctx.
func priorityModel(ctx context.Context, model string) string {
	if ctx != nil {
		if routeModel, ok := ctx.Value(priorityModelKey{}).(string); ok && routeModel != "" {
			return routeModel
		}
	}
	return model
}

// burnFirstTarget returns the burn-first credential an established session for
// model bound to bound should move to, or nil to keep the binding. Sessions already
// on a burn-first credential stay where they are.
func burnFirstTarget(candidates []*Auth, bound *Auth, model string, now time.Time) *Auth {
	if bound == nil || burnFirstActive(bound, model, now) {
		return nil
	}
	for _, candidate := range candidates {
		if candidate != nil && candidate.ID != bound.ID && burnFirstActive(candidate, model, now) {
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
