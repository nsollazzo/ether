package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/braedonsaunders/ether/internal/config"
	"github.com/braedonsaunders/ether/internal/ramcache"
	"github.com/braedonsaunders/ether/internal/store"
)

func TestCacheStartupFallback(t *testing.T) {
	for _, tc := range []struct {
		name         string
		storage      string
		blockDefault bool
	}{
		{name: "local folder unavailable", storage: "local"},
		{name: "NAS folder unavailable", storage: "shared"},
		{name: "default folder also unavailable", storage: "shared", blockDefault: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			cfgStore, err := config.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			db, err := store.Open(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			a := &App{
				opts: Options{DataDir: dir}, cfg: cfgStore, db: db,
				log: slog.Default(), memoryCache: ramcache.New(),
			}
			t.Cleanup(func() {
				for i := len(a.closers) - 1; i >= 0; i-- {
					a.closers[i]()
				}
			})
			cfg := config.Defaults(dir)
			fallback := cfg.Cache.Dir
			unavailable := filepath.Join(dir, "not-a-folder")
			if err := os.WriteFile(unavailable, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if tc.blockDefault {
				if err := os.WriteFile(fallback, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg.Cache.Dir = unavailable
			cfg.Cache.Storage = tc.storage
			if tc.storage == "shared" {
				cfg.SetCachePolicy(cfg.Cache)
			}
			if _, err := a.openStartupCache(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			if a.cache.Directory() != fallback || a.cache.Shared() || a.cache.HasDiskBackend() == tc.blockDefault {
				t.Fatalf("unexpected cache backend: folder %q, shared %v, pass-through %v",
					a.cache.Directory(), a.cache.Shared(), !a.cache.HasDiskBackend())
			}
			if issue := a.cacheStartupIssue; issue == nil || issue.dir != unavailable || issue.reason == nil {
				t.Fatalf("missing startup issue for %q: %+v", unavailable, issue)
			}
		})
	}
}
