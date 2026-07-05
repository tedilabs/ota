package main

// QW-2 — smoke test that the --readonly CLI flag registers and parses
// cleanly. Combined with --version so run() short-circuits before it
// tries to launch the Bubbletea program.

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Run_ReadOnlyFlag_ParsesCleanly(t *testing.T) {
	// t.Setenv isolates any lingering env; --version returns 0 without
	// touching config so this test is safe in CI.
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	require.NoError(t, err)

	code := run([]string{"--readonly", "--version"}, stdout, stderr)
	assert.Equal(t, 0, code, "`--readonly --version` must exit cleanly (flag registered)")

	// Confirm the unknown-flag path is NOT hit — bad flags print
	// "flag provided but not defined" to stderr and return 2.
	_ = stderr.Close()
	stderrBytes, err := os.ReadFile(stderr.Name())
	require.NoError(t, err)
	assert.NotContains(t, string(stderrBytes), "flag provided but not defined",
		"--readonly must be a registered flag, not an unknown one")
}
