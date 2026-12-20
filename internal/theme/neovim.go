package theme

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Canonical validates identifiers for preferences and config without loading
// any plugins. Neovim's file names are case-sensitive.
func Canonical(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, NeovimPrefix) {
		mu.RLock()
		_, ok := neovimRoots[name]
		mu.RUnlock()
		if ok {
			return name, true
		}
		return "default", false
	}
	t, ok := Lookup(name)
	return t.Name, ok
}

// Resolve is for explicit selection and startup only, never completion, config
// parsing or rendering. Callers keep the previous palette on import failure.
func Resolve(name string) (Theme, error) {
	name = strings.TrimSpace(name)
	if !strings.HasPrefix(name, NeovimPrefix) {
		pal, _ := Lookup(name)
		return pal, nil
	}
	mu.RLock()
	root := neovimRoots[name]
	mu.RUnlock()
	if root == "" {
		return Theme{}, fmt.Errorf("Neovim theme %q is not installed", name)
	}
	pal, err := loadNeovim(root, name, false)
	if err != nil {
		return Theme{}, fmt.Errorf("cannot load %s: %w", name, err)
	}
	return pal, nil
}

// Data is passed via argv, never interpolated into Ex or Lua code. -l keeps
// the invoking terminal separate from the editor and exits on Lua errors.
const importScript = `
local root, scheme, output = arg[1], arg[2], arg[3]
vim.o.termguicolors = true
vim.opt.runtimepath:prepend(root)
-- Some variants require the base scheme to initialize shared options.
-- Retry only when the base entry point belongs to this exact plugin.
local ok, err = pcall(vim.cmd.colorscheme, scheme)
if not ok then
  local base = scheme:match("^(.+)[-_][^-_]+$")
  local function present(ext)
    return base and vim.fn.filereadable(root.."/colors/"..base..ext)==1
  end
  if not (present(".vim") or present(".lua")) then error(err) end
  vim.cmd.colorscheme(base)
  vim.cmd.colorscheme(scheme)
end
local groups = {}
for i=4,#arg do
  local key = arg[i]
  local raw = vim.api.nvim_get_hl(0, {name=key, link=false, create=false})
  local attrs = {}
  for _,k in ipairs({"fg", "bg"}) do
    if raw[k] then attrs[k] = string.format("#%06X", raw[k]) end
  end
  if key == "Normal" and not raw.bg then attrs.bg = "NONE" end
  if raw.bold then attrs.bold=true end
  if raw.reverse then attrs.reverse=true end
  if next(attrs) then groups[key]=attrs end
end
assert(vim.fn.writefile({vim.json.encode({name="nvim:"..scheme,highlights=groups})},output)==0)
`

func importNeovim(root, name string) (definition, error) {
	var empty definition
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		return empty, errors.New("Neovim is unavailable on PATH")
	}
	work, err := os.MkdirTemp("", "hoshi-nvim-*")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(work)
	output := filepath.Join(work, "result.json")
	args := []string{"--clean", "--headless", "-i", "NONE", "-n", "-l", "-", root, strings.TrimPrefix(name, NeovimPrefix), output}
	var groups []string
	for _, r := range roles(&Theme{}) {
		groups = append(groups, r.group)
	}
	slices.Sort(groups)
	args = append(args, slices.Compact(groups)...)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, nvim, args...)
	cmd.Dir = work
	cmd.Env = append(cmd.Environ(), "XDG_CACHE_HOME="+work, "XDG_STATE_HOME="+work)
	cmd.Stdin = strings.NewReader(importScript)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, fmt.Errorf("Neovim --clean failed (%w), check the plugin's dependencies or export from your editor", err)
	}
	d, err := readDefinition(output, name)
	if err != nil {
		return empty, errors.New("no valid highlight data returned")
	}
	return d, nil
}
