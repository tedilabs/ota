package main

// `ota completion bash|zsh|fish` prints a hand-written completion script for
// the requested shell to stdout. ota uses the standard `flag` package (not
// cobra), so completions are maintained as raw string constants below.
//
// Usage:
//
//	# bash
//	eval "$(ota completion bash)"
//	# zsh
//	eval "$(ota completion zsh)"
//	# fish
//	ota completion fish | source
//
// Keep the flag list in sync with `run()` in main.go.

import (
	"fmt"
	"io"
)

// runCompletion writes the completion script for `shell` to stdout, or a
// short usage error to stderr. Returns the process exit code.
func runCompletion(shell string, stdout, stderr io.Writer) int {
	switch shell {
	case "bash":
		fmt.Fprint(stdout, bashCompletion)
	case "zsh":
		fmt.Fprint(stdout, zshCompletion)
	case "fish":
		fmt.Fprint(stdout, fishCompletion)
	case "":
		fmt.Fprintln(stderr, "ota: completion requires a shell argument (bash, zsh, fish)")
		return 2
	default:
		fmt.Fprintf(stderr, "ota: unsupported shell %q (valid: bash, zsh, fish)\n", shell)
		return 2
	}
	return 0
}

// bashCompletion is a minimal Bash completion. It offers flag names after a
// leading `-`, the `completion` subcommand at position 1, and the shell list
// after `completion`.
const bashCompletion = `# bash completion for ota                                 -*- shell-script -*-
_ota() {
    local cur prev flags subcmds shells
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    flags="--config --profile --token-env --debug --poll-interval --version --check --help -h"
    subcmds="completion"
    shells="bash zsh fish"

    case "${prev}" in
        completion)
            COMPREPLY=($(compgen -W "${shells}" -- "${cur}"))
            return 0
            ;;
        --config)
            COMPREPLY=($(compgen -f -- "${cur}"))
            return 0
            ;;
        --profile|--token-env|--poll-interval)
            # User-supplied value; no reasonable completion source.
            return 0
            ;;
    esac

    if [[ "${cur}" == -* ]]; then
        COMPREPLY=($(compgen -W "${flags}" -- "${cur}"))
        return 0
    fi

    if [[ ${COMP_CWORD} -eq 1 ]]; then
        COMPREPLY=($(compgen -W "${subcmds} ${flags}" -- "${cur}"))
        return 0
    fi
}
complete -F _ota ota
`

// zshCompletion works both under `eval "$(ota completion zsh)"` and when saved
// to a file named `_ota` on $fpath. The trailing `compdef` registers the
// function for the `ota` command in the current shell (eval path).
const zshCompletion = `#compdef ota
# zsh completion for ota                                  -*- shell-script -*-

_ota() {
    # _arguments -C writes to $context, $state, and $line; declare them
    # local so completing ota does not leak into the caller's shell.
    local context state line
    local -a flags subcmds
    flags=(
        '--config[explicit path to config.yaml (overrides XDG)]:path:_files'
        '--profile[name of the active tenant profile]:profile:'
        '--token-env[env variable name to read the API token from]:env var:'
        '--debug[enable debug logging to ~/.cache/ota/debug.log]'
        '--poll-interval[override Logs tail poll interval in seconds]:seconds:'
        '--version[print version and exit]'
        '--check[probe Okta API once and print a diagnostic]'
        '-h[show help]'
        '--help[show help]'
    )
    subcmds=(
        'completion:generate shell completion script'
    )

    _arguments -C \
        $flags \
        '1: :->cmd' \
        '*::arg:->args'

    case $state in
        cmd)
            _describe 'command' subcmds
            ;;
        args)
            case $words[1] in
                completion)
                    _values 'shell' 'bash' 'zsh' 'fish'
                    ;;
            esac
            ;;
    esac
}

compdef _ota ota
`

// fishCompletion registers per-flag completions plus the `completion` subcommand
// and its shell argument.
const fishCompletion = `# fish completion for ota                                 -*- shell-script -*-

complete -c ota -f
complete -c ota -l config        -d 'explicit path to config.yaml (overrides XDG)' -r -F
complete -c ota -l profile       -d 'name of the active tenant profile' -x
complete -c ota -l token-env     -d 'env variable name to read the API token from' -x
complete -c ota -l debug         -d 'enable debug logging to ~/.cache/ota/debug.log'
complete -c ota -l poll-interval -d 'override Logs tail poll interval in seconds' -x
complete -c ota -l version       -d 'print version and exit'
complete -c ota -l check         -d 'probe Okta API once and print a diagnostic'
complete -c ota -s h -l help     -d 'show help'

complete -c ota -n '__fish_use_subcommand' -a 'completion' -d 'generate shell completion script'
complete -c ota -n '__fish_seen_subcommand_from completion' -a 'bash' -d 'Bash completion script'
complete -c ota -n '__fish_seen_subcommand_from completion' -a 'zsh'  -d 'Zsh completion script'
complete -c ota -n '__fish_seen_subcommand_from completion' -a 'fish' -d 'Fish completion script'
`
