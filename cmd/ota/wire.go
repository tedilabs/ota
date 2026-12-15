package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/tedilabs/ota/internal/apilog"
	"github.com/tedilabs/ota/internal/app"
	"github.com/tedilabs/ota/internal/clock"
	"github.com/tedilabs/ota/internal/config"
	"github.com/tedilabs/ota/internal/keys"
	"github.com/tedilabs/ota/internal/logger"
	"github.com/tedilabs/ota/internal/okta"
	"github.com/tedilabs/ota/internal/oktastatus"
	"github.com/tedilabs/ota/internal/service"
)

// WireInput bundles inputs needed by Wire.
type WireInput struct {
	ConfigPath string
	Profile    string
	TokenEnv   string
	Debug      bool
	PollSec    int
	// RefreshSec, when >= 0, overrides both cfg.Refresh.DefaultSeconds
	// and cfg.Refresh.LogsSeconds. Sourced from `-r`/`--refresh`
	// (k9s-style). A negative value (the flag default -1) falls through
	// to config; 0 explicitly disables auto-refresh; positive values
	// below 500ms are clamped up to the 500ms floor.
	RefreshSec float64
}

// Wire is the single explicit dependency-assembly point. It loads config,
// resolves the active profile and token, constructs the Okta client, wires
// services, and returns the App Shell ready for tea.Program.
func Wire(ctx context.Context, in WireInput) (app.Model, config.Config, error) {
	// 1. Load config (XDG or explicit --config).
	res, err := config.LoadWithWarnings(config.LoadOptions{ExplicitPath: in.ConfigPath})
	cfg := res.Config
	if err != nil && !os.IsNotExist(errors.Unwrap(err)) {
		// Missing file is acceptable (we operate on defaults + env), but any
		// other load error is fatal so users see the misconfiguration.
		return app.Model{}, cfg, err
	}
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "ota: warning:", w)
	}

	// 2. Pick profile.
	profileName, profile, err := pickProfile(cfg, in.Profile)
	if err != nil {
		return app.Model{}, cfg, err
	}

	// 3. Resolve token via the app's precedence rules (env only; REQ-C05 AC-1).
	token, _, err := app.ResolveToken(app.ResolveTokenInput{
		CLITokenEnv: in.TokenEnv,
		Profile:     profile,
	})
	if err != nil {
		return app.Model{}, cfg, err
	}

	// 4. Configure logger with a session_id.
	logPath, _ := defaultDebugLogPath()
	sessionID := uuid.NewString()
	lg, err := logger.New(logger.Options{
		FilePath:  logPath,
		Debug:     in.Debug || cfg.Debug,
		SessionID: sessionID,
	})
	if err != nil {
		return app.Model{}, cfg, err
	}

	// 5. Construct the Okta client.
	clk := clock.Real()
	apiLogDir, _ := defaultAPILogDir()
	apiRecorder, _ := apilog.New(apiLogDir, apilog.DefaultRingSize)
	httpCli := &http.Client{Transport: apiRecorder.Transport(http.DefaultTransport)}
	oktaClient, err := okta.NewClient(ctx, okta.Config{
		OrgURL:     profile.OrgURL,
		APIToken:   token,
		HTTPClient: httpCli,
	}, okta.WithClock(clk), okta.WithLogger(lg))
	if err != nil {
		return app.Model{}, cfg, err
	}

	// 6. Assemble services.
	bundle := &service.Bundle{
		Users:    service.NewUsersService(oktaClient.Users(), service.WithClock(clk), service.WithLogger(lg)),
		Groups:   service.NewGroupsService(oktaClient.Groups(), oktaClient.GroupRules(), service.WithClock(clk), service.WithLogger(lg)),
		Rules:    service.NewGroupRulesService(oktaClient.GroupRules(), oktaClient.Groups(), service.WithClock(clk), service.WithLogger(lg)),
		Policies: service.NewPoliciesService(oktaClient.Policies(), service.WithClock(clk), service.WithLogger(lg)),
		Logs: service.NewLogsService(oktaClient.Logs(), service.WithClock(clk), service.WithLogger(lg)).
			WithLimitPerFetch(cfg.Logs.LimitPerFetch),
		LogsTail: service.NewLogsTail(oktaClient.Logs()),
	}

	// 7. Keybindings.
	keymap, _, err := keys.Resolve(cfg.Keybindings)
	if err != nil {
		return app.Model{}, cfg, err
	}

	// 8. Build the App Shell.
	model := app.New(app.Deps{
		Services:       bundle,
		RateLimit:      oktaClient.RateLimitMonitor(),
		Keys:           keymap,
		Clock:          clk,
		Logger:         lg,
		Profile:        profileName,
		OrgURL:         profile.OrgURL,
		UsersPort:                oktaClient.Users(),
		GroupsPort:               oktaClient.Groups(),
		GroupRulesPort:           oktaClient.GroupRules(),
		PoliciesPort:             oktaClient.Policies(),
		LogsPort:                 oktaClient.Logs(),
		AppsPort:                 oktaClient.Apps(),
		AuthenticatorsPort:       oktaClient.Authenticators(),
		NetworkZonesPort:         oktaClient.NetworkZones(),
		AuthorizationServersPort: oktaClient.AuthorizationServers(),
		APITokensPort:            oktaClient.APITokens(),
		AdministratorsPort:       oktaClient.Administrators(),
		APIRecorder:              apiRecorder,
		LogsRefreshInterval:    resolveLogsRefreshInterval(cfg.Refresh, in.RefreshSec),
		DefaultRefreshInterval: resolveDefaultRefreshInterval(cfg.Refresh, in.RefreshSec),
		// v0.2.2 #190 — kick the status.okta.com probe by default;
		// override via cfg.OktaStatusEndpoint when self-hosted Okta
		// orgs run a different statuspage (rare).
		OktaStatusEndpoint: oktastatus.DefaultEndpoint,
	})
	return model, cfg, nil
}

// defaultAPILogDir returns the per-user cache directory the API
// recorder writes NDJSON logs into. Honors os.UserCacheDir which
// resolves to:
//
//   - macOS:   ~/Library/Caches/ota/api
//   - Linux:   $XDG_CACHE_HOME/ota/api  (or ~/.cache/ota/api)
//   - Windows: %LocalAppData%\ota\api
//
// Returns an empty string + error when the user cache dir cannot be
// resolved — the recorder treats that path as "disabled" and runs
// in memory only.
func defaultAPILogDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "ota", "api"), nil
}

func pickProfile(cfg config.Config, override string) (string, config.Profile, error) {
	if override != "" {
		p, ok := cfg.Profiles[override]
		if !ok {
			return "", config.Profile{}, fmt.Errorf("ota: profile %q not found in config", override)
		}
		return override, p, nil
	}
	// Auto-select when exactly one profile exists.
	if len(cfg.Profiles) == 1 {
		for n, p := range cfg.Profiles {
			return n, p, nil
		}
	}
	if len(cfg.Profiles) == 0 {
		// Environment-only path: synthesize a default profile from OKTA_ORG_URL.
		if orgURL := os.Getenv("OKTA_ORG_URL"); orgURL != "" {
			return "env", config.Profile{OrgURL: orgURL, APITokenEnv: "OKTA_API_TOKEN"}, nil
		}
		return "", config.Profile{}, errors.New("ota: no profile available — configure one in ~/.config/ota/config.yaml or set OKTA_ORG_URL")
	}
	return "", config.Profile{}, errors.New("ota: multiple profiles configured — pass --profile <name>")
}

// refreshFloor bounds how tight a CLI-provided interval can be. Sub-500ms
// polling risks self-inflicted 429s and burns operator terminals for no
// observable benefit; k9s and friends pick a similar floor.
const refreshFloor = 500 * time.Millisecond

// resolveRefreshOverride translates a CLI-provided override into a Duration
// according to the shared semantics (negative = no override; 0 = explicit
// disable; positive with a 500ms floor). Returns (duration, true) when the
// CLI value governs, or (0, false) when the caller should defer to config.
func resolveRefreshOverride(overrideSec float64) (time.Duration, bool) {
	if overrideSec < 0 {
		return 0, false
	}
	if overrideSec == 0 {
		return 0, true
	}
	d := time.Duration(overrideSec * float64(time.Second))
	if d < refreshFloor {
		d = refreshFloor
	}
	return d, true
}

// resolveDefaultRefreshInterval picks the cadence for non-Logs lists. A
// non-negative CLI override wins over config: 0 explicitly disables
// auto-refresh; positive values are clamped up to a 500ms floor. A
// negative override (the flag default -1) means "use config" and
// cfg.DefaultSeconds applies.
func resolveDefaultRefreshInterval(cfg config.RefreshConfig, overrideSec float64) time.Duration {
	if d, ok := resolveRefreshOverride(overrideSec); ok {
		return d
	}
	return time.Duration(cfg.DefaultSeconds) * time.Second
}

// resolveLogsRefreshInterval picks the cadence for the Logs tail. Same
// override semantics as resolveDefaultRefreshInterval. `-r` overrides
// both surfaces until a distinct `--logs-refresh` (or config) knob
// exists.
func resolveLogsRefreshInterval(cfg config.RefreshConfig, overrideSec float64) time.Duration {
	if d, ok := resolveRefreshOverride(overrideSec); ok {
		return d
	}
	return time.Duration(cfg.LogsSeconds) * time.Second
}

func defaultDebugLogPath() (string, error) {
	cache := os.Getenv("XDG_CACHE_HOME")
	if cache == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cache = filepath.Join(home, ".cache")
	}
	return filepath.Join(cache, "ota", "debug.log"), nil
}
