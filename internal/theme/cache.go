package theme

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/iamcheyan/hoshi/internal/fsutil"
)

const cacheSuffix = ".hoshi.json"

type cachedTheme struct {
	Fingerprint string     `json:"fingerprint"`
	Definition  definition `json:"definition"`
}

func cacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hoshi", "themes", "nvim"), nil
}

// Hash only the selected plugin. A colorscheme can delegate its entire
// implementation to Lua or autoload files without changing its entry point.
func fingerprint(root string) (string, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "hoshi-nvim-v1\x00%s\x00", root)
	for _, sub := range []string{"colors", "lua", "autoload"} {
		dir := filepath.Join(root, sub)
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				if path == dir && errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
			if !entry.Type().IsRegular() || (filepath.Ext(path) != ".lua" && filepath.Ext(path) != ".vim") {
				return nil
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			fmt.Fprintf(hash, "%s\x00", path)
			_, err = io.Copy(hash, file)
			return err
		})
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func writeCache(path string, record cachedTheme) error {
	dir := filepath.Dir(path)
	if err := fsutil.MkdirPrivate(dir); err != nil {
		return err
	}
	tmp, err := fsutil.PrivateTemp(dir, ".theme-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(record)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return fsutil.Replace(tmp.Name(), path)
}

func loadNeovim(root, name string, force bool) (Theme, error) {
	dir, dirErr := cacheDir()
	path := filepath.Join(dir, strings.TrimPrefix(name, NeovimPrefix)+cacheSuffix)
	key, hashErr := fingerprint(root)
	if dirErr == nil && hashErr == nil && !force {
		var record cachedTheme
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && readThemeJSON(path, &record) == nil && record.Fingerprint == key && record.Definition.Name == name && len(record.Definition.Highlights) > 0 {
			if pal, err := record.Definition.apply(Default()); err == nil {
				return pal, nil
			}
		}
	}
	d, err := importNeovim(root, name)
	if err != nil {
		return Theme{}, err
	}
	pal, err := d.apply(Default())
	if err != nil {
		return Theme{}, err
	}
	// A read-only cache should not block interactive selection. Explicit
	// refresh commands do need to know whether the snapshot was published.
	if err = errors.Join(dirErr, hashErr); err == nil {
		err = writeCache(path, cachedTheme{key, d})
	}
	if force && err != nil {
		return Theme{}, err
	}
	return pal, nil
}
