package auth

import (
	"context"
	"strings"
	"sync/atomic"

	internalconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreusage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

// clientKeyExclusions maps a client API key to the credentials its requests never use.
type clientKeyExclusions map[string]map[string]struct{}

// currentClientKeyExclusions is process-wide, like the client keys it extends: every
// request entry point records the authenticated key on the context, and selection reads
// it from there, including paths that never see the Manager.
var currentClientKeyExclusions atomic.Pointer[clientKeyExclusions]

// applyClientKeySettings replaces the per-key credential exclusions from config.
func applyClientKeySettings(cfg *internalconfig.Config) {
	var next clientKeyExclusions
	if cfg != nil {
		for _, setting := range cfg.APIKeySettings {
			key := strings.TrimSpace(setting.Key)
			if key == "" {
				continue
			}
			for _, credential := range setting.ExcludedCredentials {
				credential = strings.TrimSpace(credential)
				if credential == "" {
					continue
				}
				if next == nil {
					next = make(clientKeyExclusions)
				}
				if next[key] == nil {
					next[key] = make(map[string]struct{})
				}
				next[key][credential] = struct{}{}
			}
		}
	}
	currentClientKeyExclusions.Store(&next)
}

// clientKeyExcludedCredentials returns the credentials the request's client key may not use.
func clientKeyExcludedCredentials(ctx context.Context) map[string]struct{} {
	exclusions := currentClientKeyExclusions.Load()
	if exclusions == nil || len(*exclusions) == 0 {
		return nil
	}
	key := coreusage.APIKeyFromContext(ctx)
	if key == "" {
		return nil
	}
	return (*exclusions)[key]
}

// credentialExcluded matches a credential by ID or by auth file name.
func credentialExcluded(excluded map[string]struct{}, auth *Auth) bool {
	if len(excluded) == 0 || auth == nil {
		return false
	}
	if _, ok := excluded[auth.ID]; ok {
		return true
	}
	if name := strings.TrimSpace(auth.FileName); name != "" {
		if _, ok := excluded[name]; ok {
			return true
		}
	}
	return false
}
