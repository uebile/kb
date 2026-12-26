package adapter

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/compozy/kb/internal/models"
	"github.com/tidwall/jsonc"
)

type aliasConfig struct {
	Options struct {
		Base  string              `json:"baseUrl"`
		Paths map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

func nearestAliases(f models.ScannedSourceFile) (aliasConfig, string) {
	dir := filepath.Dir(f.RelativePath)
	root := filepath.Dir(f.AbsolutePath)
	for d := dir; d != "." && filepath.IsLocal(d); d = filepath.Dir(d) {
		root = filepath.Dir(root)
	}
	if !filepath.IsLocal(f.RelativePath) {
		return aliasConfig{}, ""
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return aliasConfig{}, ""
	}
	defer func() { _ = r.Close() }()
	for {
		for _, base := range []string{"tsconfig.json", "jsconfig.json"} {
			rel := filepath.Join(dir, base)
			stat, err := r.Lstat(rel)
			if err != nil || !stat.Mode().IsRegular() || stat.Size() > 1<<20 {
				continue
			}
			handle, err := r.Open(rel)
			if err != nil {
				return aliasConfig{}, ""
			}
			data, err := io.ReadAll(io.LimitReader(handle, 1<<20))
			_ = handle.Close()
			var cfg aliasConfig
			if err != nil || json.Unmarshal(jsonc.ToJSON(data), &cfg) != nil {
				return aliasConfig{}, ""
			}
			return cfg, filepath.Join(root, dir, cfg.Options.Base)
		}
		if dir == "." {
			break
		}
		dir = filepath.Dir(dir)
	}
	return aliasConfig{}, ""
}

func resolvePathAlias(f models.ScannedSourceFile, spec string, files map[string]models.ScannedSourceFile) (models.ScannedSourceFile, bool) {
	cfg, base := nearestAliases(f)
	keys := make([]string, 0, len(cfg.Options.Paths))
	for pattern := range cfg.Options.Paths {
		keys = append(keys, pattern)
	}
	sort.Strings(keys)
	best, match := "", ""
	for _, pattern := range keys {
		if pattern == spec {
			best = pattern
			match = ""
			break
		}
		left, right, wild := strings.Cut(pattern, "*")
		if !wild || strings.Contains(right, "*") || len(spec) < len(left)+len(right) || !strings.HasPrefix(spec, left) || !strings.HasSuffix(spec, right) {
			continue
		}
		if best == "" || len(left) > strings.Index(best, "*") {
			best = pattern
			match = spec[len(left) : len(spec)-len(right)]
		}
	}
	for _, raw := range cfg.Options.Paths[best] {
		dest := strings.Replace(raw, "*", match, 1)
		if filepath.IsAbs(dest) {
			continue
		}
		rel, err := filepath.Rel(filepath.Dir(f.AbsolutePath), filepath.Join(base, dest))
		if err != nil {
			continue
		}
		if hit, ok := resolveRelativeImportFile(f, "./"+rel, files); ok {
			return hit, true
		}
	}
	return models.ScannedSourceFile{}, false
}
