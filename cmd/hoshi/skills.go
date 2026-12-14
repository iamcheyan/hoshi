package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	pisession "github.com/iamcheyan/hoshi/internal/session"
	"gopkg.in/yaml.v3"
)

type skill struct {
	Name, Description, Path string
	ManualOnly              bool
	Warnings                []string
}

var skillName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Project resources are opt-in; a project's own files cannot grant that trust.
func discoverSkills(cwd string) []skill {
	skills, _ := scanSkills(cwd)
	return skills
}

type skillSettings struct {
	Skills         []string          `json:"skills"`
	EnableCommands *bool             `json:"enableSkillCommands"`
	Packages       []json.RawMessage `json:"packages"`
}

func loadSkillSettings(dir string) (skillSettings, error) {
	var settings skillSettings
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if os.IsNotExist(err) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	err = json.Unmarshal(data, &settings)
	return settings, err
}

func loadSkillSettingsInRoot(dir, workspace string) (skillSettings, error) {
	if workspace == "" {
		return loadSkillSettings(dir)
	}
	var settings skillSettings
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return settings, err
	}
	defer root.Close()
	f, err := root.Open(filepath.Join(".pi", "settings.json"))
	if os.IsNotExist(err) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	defer f.Close()
	err = json.NewDecoder(f).Decode(&settings)
	return settings, err
}

func skillCommandsEnabled(cwd string, confined ...bool) bool {
	enabled := true
	for _, dir := range skillSettingsDirs(cwd) {
		workspace := ""
		if len(confined) > 0 && confined[0] && dir == filepath.Join(cwd, ".pi") {
			workspace = cwd
		}
		settings, err := loadSkillSettingsInRoot(dir, workspace)
		if err == nil && settings.EnableCommands != nil {
			enabled = *settings.EnableCommands
		}
	}
	return enabled
}

func skillSettingsDirs(cwd string) []string {
	dirs := []string{pisession.AgentDir()}
	if os.Getenv("HOSHI_TRUST_PROJECT_SKILLS") == "1" {
		dirs = append(dirs, filepath.Join(cwd, ".pi"))
	}
	return dirs
}

func scanSkills(cwd string) ([]skill, []string) {
	return scanSkillsInRoot(cwd, "")
}

func scanSkillsInRoot(cwd, workspace string) ([]skill, []string) {
	var confined *os.Root
	if workspace != "" {
		var err error
		workspace, err = filepath.Abs(workspace)
		if err != nil {
			return nil, []string{err.Error()}
		}
		confined, err = os.OpenRoot(workspace)
		if err != nil {
			return nil, []string{err.Error()}
		}
		defer confined.Close()
	}
	home, _ := os.UserHomeDir()
	roots := []string{filepath.Join(pisession.AgentDir(), "skills"), filepath.Join(home, ".agents", "skills")}
	if os.Getenv("HOSHI_TRUST_PROJECT_SKILLS") == "1" {
		roots = append(roots, filepath.Join(cwd, ".pi", "skills"))
		for dir := cwd; ; dir = filepath.Dir(dir) {
			roots = append(roots, filepath.Join(dir, ".agents", "skills"))
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || filepath.Dir(dir) == dir {
				break
			}
		}
	}
	var diagnostics []string
	var excluded, patterns, included []string
	for _, dir := range skillSettingsDirs(cwd) {
		settingsWorkspace := ""
		if confined != nil && dir == filepath.Join(cwd, ".pi") {
			settingsWorkspace = workspace
		}
		settings, err := loadSkillSettingsInRoot(dir, settingsWorkspace)
		if err != nil {
			diagnostics = append(diagnostics, fmt.Sprintf("%s: %v", filepath.Join(dir, "settings.json"), err))
			continue
		}
		packageRoots, packageWarnings := skillPackageRoots(dir, workspace, settings.Packages)
		roots = append(roots, packageRoots...)
		diagnostics = append(diagnostics, packageWarnings...)
		for _, path := range settings.Skills {
			glob := strings.HasPrefix(path, "!")
			exclude := strings.HasPrefix(path, "-")
			include := strings.HasPrefix(path, "+")
			if glob || exclude || include {
				path = path[1:]
			}
			if path == "" {
				diagnostics = append(diagnostics, "empty skill resource path")
				continue
			}
			if path == "~" {
				path = home
			} else if strings.HasPrefix(path, "~/") {
				path = filepath.Join(home, path[2:])
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			path, err = filepath.Abs(path)
			if err != nil {
				diagnostics = append(diagnostics, err.Error())
				continue
			}
			if glob {
				if _, err := filepath.Match(path, path); err != nil {
					diagnostics = append(diagnostics, fmt.Sprintf("invalid skill exclusion %q: %v", path, err))
					continue
				}
				patterns = append(patterns, path)
			} else if exclude {
				excluded = append(excluded, path)
			} else {
				if include {
					included = append(included, path)
				}
				roots = append(roots, path)
			}
		}
	}
	isExcluded := func(path string) bool {
		path, err := filepath.Abs(path)
		if err != nil {
			return true
		}
		for _, x := range included {
			if skillPathWithin(x, path) {
				return false
			}
		}
		for p := path; ; p = filepath.Dir(p) {
			for _, x := range excluded {
				if p == x {
					return true
				}
			}
			for _, pattern := range patterns {
				if skillGlobMatch(pattern, p) {
					return true
				}
			}
			if filepath.Dir(p) == p {
				break
			}
		}
		return false
	}
	var result []skill
	seen := map[string]string{}
	for _, root := range roots {
		root, err := filepath.Abs(root)
		if err != nil || isExcluded(root) {
			continue
		}
		var filesystem fs.FS = os.DirFS(filepath.VolumeName(root) + string(filepath.Separator))
		walkRoot := strings.TrimPrefix(strings.TrimPrefix(root, filepath.VolumeName(root)), string(filepath.Separator))
		if walkRoot == "" {
			walkRoot = "."
		}
		if confined != nil {
			walkRoot, err = filepath.Rel(workspace, root)
			if err != nil || filepath.IsAbs(walkRoot) || walkRoot == ".." || strings.HasPrefix(walkRoot, ".."+string(filepath.Separator)) {
				continue
			}
			filesystem = confined.FS()
		}
		walkRoot = filepath.ToSlash(walkRoot)
		err = fs.WalkDir(filesystem, walkRoot, func(name string, d fs.DirEntry, err error) error {
			path := root
			if name != walkRoot {
				path = filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(name, walkRoot+"/")))
			}
			if isExcluded(path) {
				if d != nil && d.IsDir() {
					for _, x := range included {
						if skillPathWithin(path, x) {
							return nil
						}
					}
					return fs.SkipDir
				}
				return nil
			}
			if err != nil {
				if !os.IsNotExist(err) {
					diagnostics = append(diagnostics, fmt.Sprintf("%s: %v", path, err))
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			// Explicit files and Markdown files directly in a skill root are supported.
			if d.Name() != "SKILL.md" && !(strings.EqualFold(filepath.Ext(path), ".md") && (path == root || filepath.Dir(path) == root)) {
				return nil
			}
			var s skill
			if confined != nil {
				var f *os.File
				f, err = confined.Open(filepath.FromSlash(name))
				if err == nil {
					s, _, err = parseSkillFile(path, f)
					f.Close()
				}
			} else {
				s, _, err = readSkill(path)
			}
			if err != nil {
				diagnostics = append(diagnostics, fmt.Sprintf("%s: %v", path, err))
				return nil
			}
			for _, warning := range s.Warnings {
				diagnostics = append(diagnostics, fmt.Sprintf("%s: %s", path, warning))
			}
			if previous, ok := seen[s.Name]; ok {
				if previous == path {
					return nil
				}
				diagnostics = append(diagnostics, fmt.Sprintf("%s: duplicate skill %q (first: %s)", path, s.Name, previous))
				return nil
			}
			seen[s.Name] = path
			result = append(result, s)
			return nil
		})
		if err != nil {
			diagnostics = append(diagnostics, fmt.Sprintf("%s: %v", root, err))
		}
	}
	return result, diagnostics
}
func skillPathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Match path segments separately so ** can match zero or more directories.
func skillGlobMatch(pattern, path string) bool {
	var match func([]string, []string) bool
	match = func(pattern, path []string) bool {
		if len(pattern) == 0 {
			return len(path) == 0
		}
		if pattern[0] == "**" {
			return match(pattern[1:], path) || (len(path) > 0 && match(pattern, path[1:]))
		}
		if len(path) == 0 {
			return false
		}
		ok, _ := filepath.Match(pattern[0], path[0])
		return ok && match(pattern[1:], path[1:])
	}
	return match(strings.Split(filepath.ToSlash(pattern), "/"), strings.Split(filepath.ToSlash(path), "/"))
}

func readSkill(path string) (skill, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return skill{}, "", err
	}
	defer f.Close()
	return parseSkillFile(path, f)
}

func parseSkillFile(path string, f *os.File) (skill, string, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return skill{}, "", fmt.Errorf("invalid skill file")
	}
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return skill{}, "", fmt.Errorf("cannot read skill")
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return skill{}, "", fmt.Errorf("missing frontmatter")
	}
	front, body, ok := strings.Cut(text[4:], "\n---\n")
	if !ok {
		return skill{}, "", fmt.Errorf("invalid frontmatter")
	}
	var meta struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Manual      bool   `yaml:"disable-model-invocation"`
	}
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		return skill{}, "", err
	}
	if meta.Name == "" {
		if filepath.Base(path) == "SKILL.md" {
			meta.Name = filepath.Base(filepath.Dir(path))
		} else {
			meta.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
	}
	if strings.TrimSpace(meta.Description) == "" {
		return skill{}, "", fmt.Errorf("missing skill description")
	}
	var warnings []string
	if len(meta.Name) > 64 || !skillName.MatchString(meta.Name) {
		warnings = append(warnings, "invalid skill name")
	}
	if len(meta.Description) > 1024 {
		warnings = append(warnings, "skill description exceeds 1024 characters")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return skill{}, "", err
	}
	return skill{Name: meta.Name, Description: meta.Description, Path: abs, ManualOnly: meta.Manual, Warnings: warnings}, body, nil
}
func (a *app) availableSkills() []skill {
	if a.cfg.ReadOutside {
		return discoverSkills(a.cwd())
	}
	if a.cwd() == "" {
		return nil
	}
	skills, _ := scanSkillsInRoot(a.cwd(), a.cwd())
	return skills
}

func skillsPrompt(skills []skill) string {
	var b strings.Builder
	for _, s := range skills {
		if s.ManualOnly {
			continue
		}
		var name, desc, path bytes.Buffer
		xml.EscapeText(&name, []byte(s.Name))
		xml.EscapeText(&desc, []byte(s.Description))
		xml.EscapeText(&path, []byte(s.Path))
		fmt.Fprintf(&b, "<skill><name>%s</name><description>%s</description><location>%s</location></skill>\n", name.String(), desc.String(), path.String())
	}
	if b.Len() == 0 {
		return ""
	}
	return "Available skills: when relevant, use the read tool to read the skill's location before following its instructions. Resolve relative paths against its directory. Skills do not change tool permissions.\n<available_skills>\n" + b.String() + "</available_skills>"
}
func readSkillInRoot(root, path string) (skill, string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return skill{}, "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return skill{}, "", fmt.Errorf("skill outside workspace")
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return skill{}, "", err
	}
	defer r.Close()
	f, err := r.Open(rel)
	if err != nil {
		return skill{}, "", err
	}
	defer f.Close()
	return parseSkillFile(path, f)
}

func expandSkillCommand(msg string, skills []skill) (string, bool, error) {
	return expandSkillCommandInRoot(msg, skills, "")
}

// When root is set, open through os.Root so symlink swaps cannot escape it.
func expandSkillCommandInRoot(msg string, skills []skill, root string) (string, bool, error) {
	command, args, _ := strings.Cut(strings.TrimSpace(msg), " ")
	if !strings.HasPrefix(command, "/skill:") {
		return "", false, nil
	}
	name := strings.TrimPrefix(command, "/skill:")
	for _, s := range skills {
		if s.Name == name {
			var current skill
			var body string
			var err error
			if root == "" {
				current, body, err = readSkill(s.Path)
			} else {
				current, body, err = readSkillInRoot(root, s.Path)
			}
			if err != nil || current.Name != name {
				return "", true, fmt.Errorf("cannot load skill %q", name)
			}
			return fmt.Sprintf("<skill name=%q location=%q>\n%s\n</skill>\n\n%s", name, s.Path, body, args), true, nil
		}
	}
	return "", true, fmt.Errorf("unknown skill %q", name)
}
