package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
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
	routeSweepFixtureMetadata        = "sweep-fixture.json"
)

type routeSweepFixture struct {
	Viewers       []perfharness.Viewer
	MCPArgs       map[string]json.RawMessage
	PlannerDigest string
}

// TestBuildRouteSweepSQLiteFixtures exports the fully seeded databases and
// the app files they reference, before discovery and per-shard route replay.
func TestBuildRouteSweepSQLiteFixtures(t *testing.T) {
	dir := os.Getenv("ETHER_ROUTE_SWEEP_BUILD_SQLITE_FIXTURES")
	if dir == "" {
		t.Skip("requires an output directory for SQLite route sweep fixtures")
	}
	small, large := routeSweepScales("quick")
	for name, scale := range map[string]perfharness.Scale{"small": small, "large": large} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			runPerfScale(t, "route_"+name, scale, true, func(ctx context.Context, a *App, opts Options, fixture routeSweepFixture) {
				if fixture.PlannerDigest == "" {
					t.Fatal("export requires a sealed SQLite route sweep fixture")
				}
				a.Close()
				dest := filepath.Join(dir, name)
				if err := copyRouteSweepFiles(opts.DataDir, dest); err != nil {
					t.Fatalf("exporting route sweep fixture files: %v", err)
				}
				// Copy the checkpointed database byte-for-byte, including
				// stat4 sample blobs, stat row order and sampled rowids.
				if err := cloneFile(filepath.Join(opts.DataDir, "ether.db"), filepath.Join(dest, "ether.db")); err != nil {
					t.Fatalf("exporting SQLite fixture: %v", err)
				}
				metadata, err := json.Marshal(fixture)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dest, routeSweepFixtureMetadata), metadata, 0o600); err != nil {
					t.Fatal(err)
				}
			})
			t.Logf("%s: exported %d catalogue rows in %s", name, scale.Rows(), time.Since(start).Round(time.Millisecond))
		})
	}
}

func sealRouteSweepSQLiteFixture(t *testing.T, ctx context.Context, a *App, fixture *routeSweepFixture) {
	t.Helper()
	settle, cancel := context.WithTimeout(ctx, routeSweepHangTimeout)
	defer cancel()
	if err := a.waitForIdle(settle); err != nil {
		t.Fatalf("waiting for SQLite fixture seed work: %v", err)
	}

	// Do a full analysis on one connection after the final seed writes,
	// including app-installed music and its indexes. A nonzero analysis
	// limit can omit stat4 samples.
	conn, err := a.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA analysis_limit=0"); err != nil {
		t.Fatalf("enabling full SQLite fixture analysis: %v", err)
	}
	if _, err := conn.ExecContext(ctx, "ANALYZE"); err != nil {
		t.Fatalf("analyzing complete SQLite route sweep fixture: %v", err)
	}
	fixture.PlannerDigest, err = routeSweepPlannerDigest(ctx, conn)
	if err != nil {
		t.Fatalf("fingerprinting SQLite planner statistics: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckpointFull(ctx, a.db); err != nil {
		t.Fatalf("checkpointing SQLite fixture: %v", err)
	}
}

func openRouteSweepSQLiteFixture(t *testing.T, ctx context.Context, dir, name, fixtures string) routeSweepFixture {
	t.Helper()
	start := time.Now()
	src := filepath.Join(fixtures, strings.TrimPrefix(name, "route_"))
	metadata, err := os.ReadFile(filepath.Join(src, routeSweepFixtureMetadata))
	if err != nil {
		t.Fatalf("reading SQLite fixture metadata for %s: %v", name, err)
	}
	var fixture routeSweepFixture
	if err := json.Unmarshal(metadata, &fixture); err != nil {
		t.Fatalf("decoding SQLite fixture metadata for %s: %v", name, err)
	}
	if len(fixture.Viewers) < 2 || len(fixture.MCPArgs) == 0 || fixture.PlannerDigest == "" {
		t.Fatalf("incomplete SQLite fixture metadata for %s", name)
	}
	if err := copyRouteSweepFiles(src, dir); err != nil {
		t.Fatalf("restoring SQLite fixture files for %s: %v", name, err)
	}
	dbPath := filepath.Join(dir, "ether.db")
	if err := cloneFile(filepath.Join(src, "ether.db"), dbPath); err != nil {
		t.Fatalf("restoring SQLite fixture database for %s: %v", name, err)
	}
	db, err := store.OpenSQLiteReader(dbPath, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	got, err := routeSweepPlannerDigest(ctx, conn)
	if err != nil {
		t.Fatalf("reading restored SQLite fixture planner statistics for %s: %v", name, err)
	}
	if got != fixture.PlannerDigest {
		t.Fatalf("SQLite fixture planner statistics mismatch for %s (sqlite_stat1/sqlite_stat4): exported %s, restored %s", name, fixture.PlannerDigest, got)
	}
	t.Logf("%s: restored SQLite fixture and verified planner statistics in %s", name, time.Since(start).Round(time.Millisecond))
	return fixture
}

func routeSweepPlannerDigest(ctx context.Context, conn *sql.Conn) (string, error) {
	digest := sha256.New()
	encode := json.NewEncoder(digest)
	for _, table := range []struct{ name, columns string }{
		{"sqlite_stat1", "tbl, idx, stat"},
		{"sqlite_stat4", "tbl, idx, neq, nlt, ndlt, sample"},
	} {
		var present bool
		if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name=?)", table.name).Scan(&present); err != nil {
			return "", err
		}
		if !present {
			var stat4Enabled bool
			if err := conn.QueryRowContext(ctx, "SELECT sqlite_compileoption_used('ENABLE_STAT4')").Scan(&stat4Enabled); err != nil {
				return "", err
			}
			if table.name == "sqlite_stat1" || stat4Enabled {
				return "", fmt.Errorf("%s is missing after ANALYZE", table.name)
			}
		}
		if err := encode.Encode([]any{table.name, present}); err != nil {
			return "", err
		}
		if !present {
			continue // Drivers built without STAT4 have no sample table.
		}
		if err := hashRouteSweepStatsRows(ctx, conn, encode, table.name, table.columns); err != nil {
			return "", fmt.Errorf("%s: %w", table.name, err)
		}
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func hashRouteSweepStatsRows(ctx context.Context, conn *sql.Conn, encode *json.Encoder, table, columns string) error {
	rows, err := conn.QueryContext(ctx, "SELECT rowid, "+columns+" FROM "+table+" ORDER BY rowid")
	if err != nil {
		return err
	}
	defer rows.Close()
	values := make([]any, 2+strings.Count(columns, ","))
	dest := make([]any, len(values))
	for i := range values {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		if err := encode.Encode(values); err != nil {
			return err
		}
	}
	return rows.Err()
}
