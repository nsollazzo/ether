package perfharness

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/pluginitems"
	"github.com/braedonsaunders/ether/internal/plugins"
)

// pluginFixtureLibraryID is the seeded plugin library's id. It is far above
// the builtin ids 1 and 2 and below the MediaBrowser personal-view bit, so it
// is a normal library everywhere.
const pluginFixtureLibraryID = 100

// pluginFixturePluginID and pluginFixtureKindKey name the seeded plugin kind.
// No plugin record is installed: the library is browsable through the console
// and the plugin item store, which is what the browse bounds measure. A
// frontend only publishes it once a real plugin installs the same (plugin,
// kind), which the synthetic fixture deliberately does not do.
const (
	pluginFixturePluginID = "community.example.perf"
	pluginFixtureKindKey  = "clip"
)

// pluginFixtureDecl is the installed declaration for the seeded kind: one
// flat, playable level, browsable by title and year with a genre facet, so
// the console's plugin-library browser exercises the indexed paths.
func pluginFixtureDecl() plugins.MediaKindMeta {
	decl := plugins.MediaKindMeta{
		Key:     pluginFixtureKindKey,
		Label:   "Clips",
		Library: plugins.KindLibraryDecl{Name: "Field Clips"},
		Levels:  []plugins.KindLevel{{Key: "clip", Label: "Clip", Playable: true}},
		Fields: []plugins.KindField{
			{Key: "genre", Type: "string", Label: "Genre", Indexed: true},
		},
		Browse: plugins.KindBrowseDecl{Sorts: []string{"title", "year"}, Facets: []string{"genre"}, Search: true},
		Sync:   plugins.KindSyncDecl{Mode: plugins.KindSyncPull},
	}
	decl.Present.MediaBrowser = &core.MediaBrowserPresentation{CollectionType: "movies"}
	decl.Present.Stremio = &core.StremioPresentation{Type: "movie"}
	return decl
}

// seedPluginLibrary writes one plugin library with n flat, playable items and
// its maintained tally. It mirrors the rows pluginitems.UpsertKind and the
// pull sync would write. Use the same bounded batches as catalogue fixtures
// so a million items never have to commit one multi-gigabyte WAL transaction.
func seedPluginLibrary(ctx context.Context, db *sql.DB, n int, live bool) error {
	if n <= 0 {
		return nil
	}
	declJSON, err := json.Marshal(pluginFixtureDecl())
	if err != nil {
		return err
	}
	presentJSON, err := json.Marshal(pluginFixtureDecl().Present)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := int64(1700000000)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO libraries(id, key, name, source, media_type, plugin_id, kind_key, present, sort, hidden, created_at, updated_at)
VALUES(?, ?, 'Field Clips', 'plugin', '', ?, ?, ?, ?, 0, ?, ?)`,
		pluginFixtureLibraryID, "pk-"+pluginFixturePluginID+"-"+pluginFixtureKindKey,
		pluginFixturePluginID, pluginFixtureKindKey, string(presentJSON),
		pluginFixtureLibraryID, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO libraries_seq(id, next) VALUES(1, ?)
ON CONFLICT(id) DO UPDATE SET next = MAX(next, ?)`,
		pluginFixtureLibraryID+1, pluginFixtureLibraryID+1); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO plugin_kinds(plugin_id, kind_key, library_id, decl, decl_hash, schema_version)
VALUES(?, ?, ?, ?, ?, 1)`,
		pluginFixturePluginID, pluginFixtureKindKey, pluginFixtureLibraryID, string(declJSON), "fixture"); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	g := &generator{ctx: ctx, db: db}
	defer func() {
		if g.tx != nil {
			_ = g.tx.Rollback()
		}
	}()
	reindex := func() error { return nil }
	if !live {
		// The batch uses the member primary key. Build the secondary browse
		// indexes once after the load, like the catalogue indexes.
		reindex, err = setAsideIndexes(ctx, db, "plugin_facet_number_member")
		if err != nil {
			return err
		}
		g.beforeCommit = pluginitems.FlushNumericFacetInserts
	}
	const columns = `item_ref, seq, plugin_id, kind_key, library_id, external_id,
		level, title, sort_title, year, rating, playable, added_at, updated_at, seen_at`

	titles := []string{"Field Clip", "Harbour Clip", "Signal Clip", "Winter Clip", "Glass Clip", "Echo Clip", "Stone Clip", "Iron Clip", "Paper Clip", "Ocean Clip"}
	refs := make([]core.ItemRef, min(n, fixtureBatch))
	ids := make([]string, len(refs))
	for start := 0; start < n; start += fixtureBatch {
		size := min(len(refs), n-start)
		for j := range size {
			ids[j] = fmt.Sprintf("clip-%07d", start+j)
			refs[j] = core.NewItemRef(pluginFixturePluginID, pluginFixtureKindKey, ids[j])
		}
		if !live {
			g.tx, err = db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			if err := pluginitems.StageNumericFacetInserts(ctx, g.tx, refs[:size]); err != nil {
				return err
			}
		}
		for j := range size {
			i := start + j
			title := fmt.Sprintf("%s %07d", titles[i%len(titles)], i)
			year := 1970 + (i % 55)
			rating := float64((i % 100)) / 10
			if err := g.insert("plugin_items", columns, string(refs[j]), int64(i+1), pluginFixturePluginID, pluginFixtureKindKey, pluginFixtureLibraryID, ids[j],
				"clip", title, title, year, rating, 1, now, now, now); err != nil {
				return fmt.Errorf("seed plugin item %d: %w", i, err)
			}
		}
	}
	if err := g.flush(); err != nil {
		return err
	}
	if err := reindex(); err != nil {
		return fmt.Errorf("plugin numeric facet indexes: %w", err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE plugin_items_seq SET next = ? WHERE id = 1`, n+1); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO plugin_item_tally(library_id, level, n) VALUES(?, 'clip', ?)
ON CONFLICT(library_id, level) DO UPDATE SET n = excluded.n`,
		pluginFixtureLibraryID, n); err != nil {
		return err
	}
	return tx.Commit()
}
