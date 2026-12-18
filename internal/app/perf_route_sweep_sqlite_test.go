package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/braedonsaunders/ether/internal/perfharness"
	"github.com/braedonsaunders/ether/internal/store"
)

const (
	routeSweepSQLiteFixturesEnv      = "ETHER_ROUTE_SWEEP_SQLITE_FIXTURES"
	routeSweepSQLiteFixtureDigestEnv = "ETHER_ROUTE_SWEEP_SQLITE_FIXTURE_DIGEST"
)

// TestBuildRouteSweepSQLiteFixtures exports the same two databases the quick
// sweep seeds locally, before it mints credentials or starts the app.
func TestBuildRouteSweepSQLiteFixtures(t *testing.T) {
	dir := os.Getenv("ETHER_ROUTE_SWEEP_BUILD_SQLITE_FIXTURES")
	if dir == "" {
		t.Skip("requires an output directory for SQLite route sweep fixtures")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	small, large := routeSweepScales("quick")
	for name, scale := range map[string]perfharness.Scale{"small": small, "large": large} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			ctx := t.Context()
			source := t.TempDir()
			db, err := store.Open(ctx, source)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			generatePerfScale(t, ctx, db, scale)
			seedPerfRouteScale(t, ctx, db, scale)
			// Keep the analyzed database verbatim, including its statistics
			// and rowids. Checkpoint before copying just the main file.
			if err := store.CheckpointFull(ctx, db); err != nil {
				t.Fatalf("checkpointing SQLite fixture: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("closing SQLite fixture: %v", err)
			}
			if err := cloneFile(filepath.Join(source, "ether.db"), filepath.Join(dir, name+".db")); err != nil {
				t.Fatalf("exporting SQLite fixture: %v", err)
			}
			t.Logf("%s: exported %d catalogue rows in %s", name, scale.Rows(), time.Since(start).Round(time.Millisecond))
		})
	}
}

func openRouteSweepSQLiteFixture(t *testing.T, ctx context.Context, dir, name, fixtures string) []perfharness.Viewer {
	t.Helper()
	start := time.Now()
	src := filepath.Join(fixtures, strings.TrimPrefix(name, "route_")+".db")
	if err := cloneFile(src, filepath.Join(dir, "ether.db")); err != nil {
		t.Fatalf("copying SQLite fixture %s: %v", src, err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	viewers, err := perfharness.MintCredentials(ctx, db, perfharness.RestrictedViewer+1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: copied SQLite fixture and minted credentials in %s", name, time.Since(start).Round(time.Millisecond))
	return viewers
}
