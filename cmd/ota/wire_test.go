package main

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/config"
)

// Test_ResolveRefreshInterval_CLIOverridesConfig pins QW-8's contract:
// a non-negative `-r`/`--refresh` overrides both
// Deps.DefaultRefreshInterval and Deps.LogsRefreshInterval, regardless
// of what cfg.Refresh holds. A negative value (the flag default -1)
// falls through to config; 0 explicitly disables auto-refresh;
// positive values under 500ms are clamped up to the 500ms floor.
func Test_ResolveRefreshInterval_CLIOverridesConfig(t *testing.T) {
	cfg := config.RefreshConfig{LogsSeconds: 10, DefaultSeconds: 10}

	t.Run("cli override wins on both surfaces", func(t *testing.T) {
		assert.Equal(t, 2*time.Second, resolveDefaultRefreshInterval(cfg, 2))
		assert.Equal(t, 2*time.Second, resolveLogsRefreshInterval(cfg, 2))
	})

	t.Run("fractional seconds honored at or above floor", func(t *testing.T) {
		assert.Equal(t, 500*time.Millisecond, resolveDefaultRefreshInterval(cfg, 0.5))
		assert.Equal(t, 500*time.Millisecond, resolveLogsRefreshInterval(cfg, 0.5))
		assert.Equal(t, 1500*time.Millisecond, resolveDefaultRefreshInterval(cfg, 1.5))
		assert.Equal(t, 1500*time.Millisecond, resolveLogsRefreshInterval(cfg, 1.5))
	})

	t.Run("small positive override clamped up to 500ms floor", func(t *testing.T) {
		assert.Equal(t, 500*time.Millisecond, resolveDefaultRefreshInterval(cfg, 0.1))
		assert.Equal(t, 500*time.Millisecond, resolveLogsRefreshInterval(cfg, 0.1))
		assert.Equal(t, 500*time.Millisecond, resolveDefaultRefreshInterval(cfg, 0.001))
		assert.Equal(t, 500*time.Millisecond, resolveLogsRefreshInterval(cfg, 0.001))
	})

	t.Run("zero override explicitly disables auto-refresh", func(t *testing.T) {
		assert.Equal(t, time.Duration(0), resolveDefaultRefreshInterval(cfg, 0))
		assert.Equal(t, time.Duration(0), resolveLogsRefreshInterval(cfg, 0))
	})

	t.Run("negative override falls through to config", func(t *testing.T) {
		assert.Equal(t, 10*time.Second, resolveDefaultRefreshInterval(cfg, -1))
		assert.Equal(t, 10*time.Second, resolveLogsRefreshInterval(cfg, -1))
		assert.Equal(t, 10*time.Second, resolveDefaultRefreshInterval(cfg, -3))
		assert.Equal(t, 10*time.Second, resolveLogsRefreshInterval(cfg, -3))
	})

	t.Run("cli override wins even when config disables auto-refresh", func(t *testing.T) {
		disabled := config.RefreshConfig{LogsSeconds: 0, DefaultSeconds: 0}
		assert.Equal(t, 2*time.Second, resolveDefaultRefreshInterval(disabled, 2))
		assert.Equal(t, 2*time.Second, resolveLogsRefreshInterval(disabled, 2))
	})

	t.Run("zero override still disables even when config would enable", func(t *testing.T) {
		// Explicit `-r 0` beats a non-zero config — user asked for silence.
		assert.Equal(t, time.Duration(0), resolveDefaultRefreshInterval(cfg, 0))
		assert.Equal(t, time.Duration(0), resolveLogsRefreshInterval(cfg, 0))
	})
}

// Test_RefreshFlag_ParsesBothShortAndLong pins the CLI contract: `-r` and
// `--refresh` are accepted as equivalent. run() short-circuits on
// --version so this exercises the flag parser without touching tea.
func Test_RefreshFlag_ParsesBothShortAndLong(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"short form -r", []string{"-r", "2", "--version"}},
		{"long form --refresh", []string{"--refresh", "2.5", "--version"}},
		{"long form -refresh (Go stdlib syntax)", []string{"-refresh=3", "--version"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, err := os.CreateTemp(t.TempDir(), "stdout")
			require.NoError(t, err)
			stderr, err := os.CreateTemp(t.TempDir(), "stderr")
			require.NoError(t, err)
			code := run(tc.args, stdout, stderr)
			require.NoError(t, stdout.Close())
			require.NoError(t, stderr.Close())
			errBytes, _ := os.ReadFile(stderr.Name())
			assert.Equal(t, 0, code, "flag parse must succeed; stderr was: %s", errBytes)
			assert.NotContains(t, string(errBytes), "flag provided but not defined",
				"both -r and --refresh must be registered")
		})
	}
}

