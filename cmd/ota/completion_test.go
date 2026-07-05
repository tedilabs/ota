package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Test_RunCompletion_Bash asserts the bash script defines a `_ota` function,
// wires it via `complete -F`, and enumerates the top-level flags so that
// tab-completion actually helps operators.
func Test_RunCompletion_Bash(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCompletion("bash", &stdout, &stderr)

	require.Equal(t, 0, code, "bash completion must exit 0")
	out := stdout.String()
	assert.Contains(t, out, "_ota()", "must define the _ota completion function")
	assert.Contains(t, out, "complete -F _ota ota", "must register _ota for the ota command")
	for _, flag := range []string{"--config", "--profile", "--token-env", "--debug", "--poll-interval", "--version", "--check"} {
		assert.Containsf(t, out, flag, "bash completion must advertise %s", flag)
	}
	assert.Contains(t, out, "completion", "must advertise the completion subcommand")
	assert.Empty(t, stderr.String(), "no stderr on success")
}

// Test_RunCompletion_Zsh checks for the #compdef marker (so a user can drop
// the file into $fpath as `_ota`) and the compdef call (so `eval "$(ota
// completion zsh)"` also registers the function immediately).
func Test_RunCompletion_Zsh(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCompletion("zsh", &stdout, &stderr)

	require.Equal(t, 0, code, "zsh completion must exit 0")
	out := stdout.String()
	assert.True(t, strings.HasPrefix(out, "#compdef ota"),
		"zsh script must start with #compdef ota so $fpath autoload works")
	assert.Contains(t, out, "_ota()", "must define the _ota function")
	assert.Contains(t, out, "compdef _ota ota",
		"must call compdef so `eval` registers the completion")
	for _, flag := range []string{"--config", "--profile", "--token-env", "--debug", "--poll-interval", "--version", "--check"} {
		assert.Containsf(t, out, flag, "zsh completion must advertise %s", flag)
	}
	assert.Empty(t, stderr.String(), "no stderr on success")
}

// Test_RunCompletion_Fish asserts fish completions cover the flags and the
// subcommand argument list.
func Test_RunCompletion_Fish(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCompletion("fish", &stdout, &stderr)

	require.Equal(t, 0, code, "fish completion must exit 0")
	out := stdout.String()
	assert.Contains(t, out, "complete -c ota", "must register completions for `ota`")
	assert.Contains(t, out, "__fish_use_subcommand",
		"must gate the `completion` subcommand on __fish_use_subcommand")
	assert.Contains(t, out, "__fish_seen_subcommand_from completion",
		"must offer bash/zsh/fish only after `completion` is seen")
	for _, flag := range []string{"config", "profile", "token-env", "debug", "poll-interval", "version", "check"} {
		assert.Containsf(t, out, "-l "+flag, "fish completion must advertise -l %s", flag)
	}
	assert.Empty(t, stderr.String(), "no stderr on success")
}

// Test_RunCompletion_MissingShell_ExitsUsage checks the no-arg case prints a
// helpful message and exits 2 (usage error).
func Test_RunCompletion_MissingShell_ExitsUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCompletion("", &stdout, &stderr)

	require.Equal(t, 2, code, "missing shell must exit 2")
	assert.Empty(t, stdout.String(), "no stdout when the request is invalid")
	assert.Contains(t, strings.ToLower(stderr.String()), "bash, zsh, fish",
		"error must enumerate the supported shells")
}

// Test_RunCompletion_UnknownShell_ExitsUsage asserts unknown shells are
// rejected with exit code 2 and a message naming the bad value.
func Test_RunCompletion_UnknownShell_ExitsUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCompletion("powershell", &stdout, &stderr)

	require.Equal(t, 2, code, "unknown shell must exit 2")
	assert.Empty(t, stdout.String(), "no completion script on error")
	assert.Contains(t, stderr.String(), "powershell",
		"error must echo the bad shell name so the operator can spot the typo")
}

// Test_Run_CompletionAfterGlobalFlags_StillPrintsScript is the regression
// guard for the review comment: an earlier version routed `completion`
// only when it was the FIRST positional argument, so
// `ota --profile foo completion bash` fell through to the TUI boot path
// instead of writing the script. flag parsing must consume `--profile foo`
// first, then the completion subcommand check should still fire.
func Test_Run_CompletionAfterGlobalFlags_StillPrintsScript(t *testing.T) {
	stdout := captureFile(t)
	stderr := captureFile(t)

	code := run([]string{"--profile", "foo", "completion", "bash"}, stdout.write, stderr.write)
	stdout.write.Close()
	stderr.write.Close()

	require.Equal(t, 0, code, "global flag before `completion` must still exit 0")
	assert.Contains(t, stdout.read(), "_ota()",
		"global flag before `completion` must still print the bash script, not launch the TUI")
	assert.Empty(t, stderr.read(), "no stderr on success")
}

// fileCapture wraps an os.Pipe pair so a test can hand run() a real
// *os.File for stdout/stderr and still read what was written. The
// completion scripts are ~1KB, well under the pipe buffer, so this
// stays synchronous.
type fileCapture struct {
	write *os.File
	r     *os.File
}

func captureFile(t *testing.T) fileCapture {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err, "os.Pipe must succeed for the capture helper")
	t.Cleanup(func() {
		_ = r.Close()
		_ = w.Close()
	})
	return fileCapture{write: w, r: r}
}

func (f fileCapture) read() string {
	b, _ := io.ReadAll(f.r)
	return string(b)
}
