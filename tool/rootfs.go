package tool

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// PathRootResolver maps an absolute path to an allowed root directory and the
// path relative to that root. The built-in file tools then use os.Root so that
// symlink swaps after the path guard check cannot escape the allowed root.
//
// The host installs this alongside SetPathGuard (BLADE derives the root from
// its configured data/skill/read roots). Without a resolver, the legacy
// path-guard behavior is preserved.
type PathRootResolver func(abs string) (root, rel string, err error)

var pathRootResolver atomic.Pointer[PathRootResolver]

// SetPathRootResolver installs the root resolver for os.Root-backed file tools.
func SetPathRootResolver(fn PathRootResolver) {
	if fn == nil {
		pathRootResolver.Store(nil)
		return
	}
	pathRootResolver.Store(&fn)
}

func pathRootResolverSet() bool { return pathRootResolver.Load() != nil }

type rootedTarget struct {
	root *os.Root
	rel  string
	abs  string
}

func (t *rootedTarget) close() {
	if t != nil && t.root != nil {
		_ = t.root.Close()
	}
}

// resolveRooted runs the regular path guard and, when a root resolver is
// installed, opens an os.Root for the allowed root containing the path.
// When no resolver is installed it returns (nil, abs, nil) so callers keep the
// legacy behavior.
func resolveRooted(tc *ToolContext, p string) (*rootedTarget, string, error) {
	abs, err := resolvePath(tc, p)
	if err != nil {
		return nil, "", err
	}
	check := abs
	if !filepath.IsAbs(check) {
		if a, aerr := filepath.Abs(check); aerr == nil {
			check = a
		}
	}
	resolver := pathRootResolver.Load()
	if resolver == nil {
		return nil, check, nil
	}
	rootDir, rel, err := (*resolver)(check)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(rootDir) == "" {
		return nil, "", errors.New("root resolver 返回空根目录")
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, "", err
	}
	return &rootedTarget{root: root, rel: filepath.ToSlash(rel), abs: check}, check, nil
}

func rootStat(t *rootedTarget, rel string) (os.FileInfo, error) {
	if t == nil {
		return nil, errors.New("no root")
	}
	return t.root.Stat(filepath.ToSlash(rel))
}

// walkRoot walks rel inside an os.Root without following directory symlinks.
// visit receives the relative-to-root path and DirEntry.
func walkRoot(root *os.Root, rel string, visit func(rel string, d fs.DirEntry) error) error {
	rel = filepath.ToSlash(rel)
	if rel == "" {
		rel = "."
	}
	f, err := root.Open(rel)
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return err
	}
	for _, e := range entries {
		child := e.Name()
		if rel != "." && rel != "" {
			child = rel + "/" + e.Name()
		}
		if e.IsDir() && skipDirs[e.Name()] {
			continue
		}
		if err := visit(child, e); err != nil {
			return err
		}
		if e.IsDir() && e.Type()&os.ModeSymlink == 0 {
			if err := walkRoot(root, child, visit); err != nil {
				return err
			}
		}
	}
	return nil
}
