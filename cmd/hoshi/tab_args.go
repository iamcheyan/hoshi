package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// normalizeTabArgs pins file arguments to the launch directory before children
// switch worktrees. The host appends --session after these arguments.
func normalizeTabArgs(args []string, cwd string) ([]string, error) {
	out := slices.Clone(args)
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			if i == len(args)-1 {
				out = out[:i]
			}
			break
		}
		flag, value, assigned := strings.Cut(args[i], "=")
		name := strings.TrimLeft(flag, "-")
		if name == flag {
			continue
		}
		switch name {
		case "provider", "endpoint", "region", "profile", "model", "thinking", "style", "theme",
			"harness", "response-timeout", "lang", "prompt", "p", "stdin", "max-input-tokens",
			"max-output-tokens", "session", "fork", "session-id", "name", "n", "export", "system-prompt":
			// A separate value may itself look like a path flag or delimiter.
			if !assigned {
				i++
			}
			continue
		case "config", "session-dir", "append-system-prompt":
		default:
			continue
		}
		if !assigned {
			i++
			if i == len(args) {
				return nil, fmt.Errorf("missing value for %s", flag)
			}
			value = args[i]
		}
		if value == "" {
			continue
		}
		path := expandPath(value)
		if !filepath.IsAbs(path) {
			if !filepath.IsAbs(cwd) {
				return nil, errors.New("tab launch directory must be absolute")
			}
			path = filepath.Join(cwd, path)
		}
		if name == "append-system-prompt" {
			// Match startupSystemText: nonexistent paths are literal text.
			info, err := os.Stat(path)
			if errors.Is(err, os.ErrPermission) {
				return nil, err
			}
			if err != nil {
				continue
			}
			if !info.Mode().IsRegular() {
				return nil, errors.New("--append-system-prompt requires text or a regular file")
			}
		}
		if assigned {
			path = flag + "=" + path
		}
		out[i] = path
	}
	return out, nil
}
