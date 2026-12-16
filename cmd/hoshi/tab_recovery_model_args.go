package main

import "strings"

// tabRecoveryModelArgs pins an explicitly selected tab model only for an
// internal child restart. A fresh user invocation must pass internal=false:
// its CLI options remain authoritative over previously saved tab settings.
// Provider and endpoint are intentionally untouched: a model alone is not
// sufficient to reconstruct a provider's endpoint or credentials.
func tabRecoveryModelArgs(args []string, selected string, internal bool) []string {
	out := make([]string, 0, len(args)+2)
	if !internal || selected == "" {
		return append(out, args...)
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out = append(out, "--model", selected)
			return append(out, args[i:]...)
		}
		flag, _, assigned := strings.Cut(arg, "=")
		if !strings.HasPrefix(flag, "-") || flag == "-" {
			out = append(out, arg)
			continue
		}
		name := strings.TrimLeft(flag, "-")
		if name == "model" {
			if !assigned && i+1 < len(args) {
				i++
			}
			continue
		}
		out = append(out, arg)
		// String and integer options consume the next token even if it looks like
		// a flag. Keep this list aligned with startup flag registration.
		switch name {
		case "config", "provider", "endpoint", "region", "profile", "thinking", "style", "theme", "harness", "response-timeout", "lang", "prompt", "p", "stdin", "max-input-tokens", "max-output-tokens", "session", "fork", "session-id", "session-dir", "name", "n", "export", "system-prompt", "append-system-prompt":
			if !assigned && i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
		}
	}
	return append(out, "--model", selected)
}

func tabArgsHasModel(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return false
		}
		flag, _, assigned := strings.Cut(arg, "=")
		if !strings.HasPrefix(flag, "-") || flag == "-" {
			continue
		}
		name := strings.TrimLeft(flag, "-")
		if name == "model" {
			return true
		}
		switch name {
		case "config", "provider", "endpoint", "region", "profile", "thinking", "style", "theme", "harness", "response-timeout", "lang", "prompt", "p", "stdin", "max-input-tokens", "max-output-tokens", "session", "fork", "session-id", "session-dir", "name", "n", "export", "system-prompt", "append-system-prompt":
			if !assigned && i+1 < len(args) {
				i++
			}
		}
	}
	return false
}
