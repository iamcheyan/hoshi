package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// skillPackageRoots reads local package resources only; it never installs or executes packages.
func skillPackageRoots(settingsDir, workspace string, declarations []json.RawMessage) ([]string, []string) {
	var roots, warnings []string
	for _, raw := range declarations {
		var source string
		var entry struct {
			Source string    `json:"source"`
			Skills *[]string `json:"skills"`
		}
		if json.Unmarshal(raw, &source) != nil {
			if err := json.Unmarshal(raw, &entry); err != nil {
				warnings = append(warnings, "invalid package declaration")
				continue
			}
			source = entry.Source
		}
		if source == "" {
			warnings = append(warnings, "empty package source")
			continue
		}
		var pinnedVersion string
		if strings.HasPrefix(source, "npm:") || strings.HasPrefix(source, "git:") || strings.Contains(source, "://") {
			original := source
			if strings.HasPrefix(source, "npm:") {
				spec := strings.TrimSpace(strings.TrimPrefix(source, "npm:"))
				if i := strings.LastIndex(spec, "@"); i > 0 {
					pinnedVersion = spec[i+1:]
				}
			}
			var ok bool
			source, ok = skillInstalledPackagePath(settingsDir, source)
			if !ok {
				warnings = append(warnings, fmt.Sprintf("package %q: unsupported or invalid package source", original))
				continue
			}
			if _, err := os.Stat(source); err != nil {
				warnings = append(warnings, fmt.Sprintf("package %q: Pi package cache unavailable", original))
				continue
			}
		}
		if source == "~" {
			source, _ = os.UserHomeDir()
		} else if strings.HasPrefix(source, "~/") {
			home, _ := os.UserHomeDir()
			source = filepath.Join(home, source[2:])
		}
		if !filepath.IsAbs(source) {
			source = filepath.Join(settingsDir, source)
		}
		source, err := filepath.Abs(source)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		var filesystem fs.FS
		base := "."
		var confined *os.Root
		if workspace != "" {
			if !skillPathWithin(workspace, source) {
				continue
			}
			confined, err = os.OpenRoot(workspace)
			if err != nil {
				warnings = append(warnings, err.Error())
				continue
			}
			base, err = filepath.Rel(workspace, source)
			if err != nil {
				confined.Close()
				continue
			}
			base = filepath.ToSlash(base)
			filesystem = confined.FS()
		} else {
			filesystem = os.DirFS(source)
		}
		var manifest struct {
			Version string `json:"version"`
			Pi      *struct {
				Skills *[]string `json:"skills"`
			} `json:"pi"`
		}
		data, readErr := fs.ReadFile(filesystem, filepath.ToSlash(filepath.Join(base, "package.json")))
		if readErr == nil {
			if err = json.Unmarshal(data, &manifest); err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: invalid package manifest: %v", source, err))
				if confined != nil {
					confined.Close()
				}
				continue
			}
		} else if !os.IsNotExist(readErr) {
			warnings = append(warnings, fmt.Sprintf("%s: %v", source, readErr))
			if confined != nil {
				confined.Close()
			}
			continue
		}
		if pinnedVersion != "" && manifest.Version != pinnedVersion {
			warnings = append(warnings, fmt.Sprintf("%s: cached npm version does not match %q", source, pinnedVersion))
			if confined != nil {
				confined.Close()
			}
			continue
		}
		patterns := []string{"skills"}
		if manifest.Pi != nil {
			patterns = nil
			if manifest.Pi.Skills != nil {
				patterns = *manifest.Pi.Skills
			}
		}
		if len(patterns) == 0 || (entry.Skills != nil && len(*entry.Skills) == 0) {
			if confined != nil {
				confined.Close()
			}
			continue
		}
		err = fs.WalkDir(filesystem, base, func(name string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.Type()&os.ModeSymlink != 0 || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(filepath.FromSlash(base), filepath.FromSlash(name))
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if d.Name() != "SKILL.md" && !strings.EqualFold(filepath.Ext(name), ".md") {
				return nil
			}
			if !skillPackageMatch(patterns, rel) {
				return nil
			}
			if entry.Skills != nil && !skillPackageMatch(*entry.Skills, rel) {
				return nil
			}
			roots = append(roots, filepath.Join(source, filepath.FromSlash(rel)))
			return nil
		})
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", source, err))
		}
		if confined != nil {
			confined.Close()
		}
	}
	return roots, warnings
}

// skillInstalledPackagePath resolves Pi's managed cache without running package managers,
// network requests, git hooks, or lifecycle scripts. Reject traversal in source names.
func skillInstalledPackagePath(settingsDir, source string) (string, bool) {
	var parts []string
	if strings.HasPrefix(source, "npm:") {
		name := strings.TrimSpace(strings.TrimPrefix(source, "npm:"))
		if i := strings.LastIndex(name, "@"); i > 0 {
			name = name[:i]
		}
		parts = strings.Split(name, "/")
		if len(parts) == 2 && strings.HasPrefix(parts[0], "@") && len(parts[0]) > 1 {
			// Scoped package.
		} else if len(parts) != 1 || strings.HasPrefix(name, "@") {
			return "", false
		}
		parts = append([]string{"npm", "node_modules"}, parts...)
	} else {
		s := strings.TrimSpace(strings.TrimPrefix(source, "git:"))
		var host, path string
		if strings.HasPrefix(s, "git@") {
			host, path, _ = strings.Cut(strings.TrimPrefix(s, "git@"), ":")
		} else if strings.Contains(s, "://") {
			u, err := url.Parse(s)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" && u.Scheme != "git") {
				return "", false
			}
			host, path = u.Hostname(), strings.TrimPrefix(u.Path, "/")
		} else {
			host, path, _ = strings.Cut(s, "/")
			if !strings.Contains(host, ".") && host != "localhost" {
				return "", false
			}
		}
		path, _, _ = strings.Cut(path, "@")
		path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
		if len(strings.Split(path, "/")) < 2 {
			return "", false
		}
		parts = append([]string{"git", host}, strings.Split(path, "/")...)
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, `\/:`) {
			return "", false
		}
	}
	return filepath.Join(append([]string{settingsDir}, parts...)...), true
}

// A directory pattern selects its descendants; exclusions apply to descendants too.
func skillPackageMatch(patterns []string, path string) bool {
	selected := false
	hasPositive := false
	for _, p := range patterns {
		if !strings.HasPrefix(p, "!") && !strings.HasPrefix(p, "-") {
			hasPositive = true
		}
	}
	if !hasPositive {
		selected = true
	}
	for _, p := range patterns {
		exclude := strings.HasPrefix(p, "!") || strings.HasPrefix(p, "-")
		p = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(p, "!"), "-"), "+")
		p = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./")
		for candidate := path; ; candidate = filepath.ToSlash(filepath.Dir(candidate)) {
			if skillGlobMatch(p, candidate) {
				selected = !exclude
				break
			}
			if candidate == "." || candidate == "/" {
				break
			}
		}
	}
	return selected
}
