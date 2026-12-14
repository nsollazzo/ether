package pluginitems

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/store"
)

const numericFacetBatchTable = "plugin_facet_number_batch"
const numericFacetBatchMigrationVersion = 61
const numericFacetBatchRefs = "SELECT item_ref FROM " + numericFacetBatchTable
const numericFacetOutsideBatch = "NOT EXISTS (SELECT 1 FROM " + numericFacetBatchTable + " WHERE item_ref=NEW.item_ref)"

func init() {
	store.RegisterLocalTable(numericFacetBatchTable)
	store.Register("pluginitems", numericFacetBatchMigrationVersion, `
CREATE TABLE `+numericFacetBatchTable+` (item_ref TEXT PRIMARY KEY) WITHOUT ROWID;
DROP TRIGGER plugin_facet_number_item_insert;
DROP TRIGGER plugin_facet_number_field_insert;
DROP TRIGGER plugin_facet_number_add;
CREATE TRIGGER plugin_facet_number_item_insert AFTER INSERT ON plugin_items WHEN `+numericFacetOutsideBatch+`
BEGIN `+numericFacetItemInsert+`; END;
CREATE TRIGGER plugin_facet_number_field_insert AFTER INSERT ON plugin_item_fields WHEN NEW.v_text='' AND `+numericFacetOutsideBatch+`
BEGIN DELETE FROM plugin_facet_number_member WHERE item_ref=NEW.item_ref AND field=NEW.field AND kind IN `+numericFacetFieldKinds+`;
`+numericFacetFieldInsert+` END;
CREATE TRIGGER plugin_facet_number_add AFTER INSERT ON plugin_facet_number_member WHEN `+numericFacetOutsideBatch+`
BEGIN `+numericFacetDelta("NEW", 1)+` END;
DROP INDEX plugin_facet_number_probe;
CREATE INDEX plugin_facet_number_probe ON plugin_facet_number_member
 (library_id,level,kind,field,shift,released DESC,added_at DESC,year DESC,item_ref) WHERE shift=0;
`)
	store.RegisterDialect("pluginitems", numericFacetBatchMigrationVersion, store.Postgres, `
DROP INDEX plugin_facet_number_probe;
CREATE INDEX plugin_facet_number_probe ON plugin_facet_number_member
 (library_id,level,kind,field,shift,released DESC,added_at DESC,year DESC,item_ref) WHERE shift=0;
`)
}

// StageNumericFacetInserts defers numeric facets for new SQLite items to the
// end of the current write transaction. Call FlushNumericFacetInserts before
// committing. Raw writes and rows already present keep their normal triggers.
func StageNumericFacetInserts(ctx context.Context, tx *sql.Tx, refs []core.ItemRef) error {
	if len(refs) == 0 {
		return nil
	}
	args := make([]any, len(refs))
	for i, ref := range refs {
		args[i] = string(ref)
	}
	values := strings.TrimSuffix(strings.Repeat("(?),", len(args)), ",")
	_, err := tx.ExecContext(ctx, `WITH incoming(item_ref) AS (VALUES `+values+`)
INSERT INTO `+numericFacetBatchTable+` SELECT w.item_ref FROM incoming w
 WHERE NOT EXISTS (SELECT 1 FROM plugin_items i WHERE i.item_ref=w.item_ref)
 AND NOT EXISTS (SELECT 1 FROM plugin_item_fields f WHERE f.item_ref=w.item_ref)
 ON CONFLICT(item_ref) DO NOTHING`, args...)
	return err
}

var insertNumericFacetBatchMembers = `INSERT INTO plugin_facet_number_member
 (library_id,level,kind,field,shift,bucket,item_ref,released,added_at,year,search_label)
 SELECT DISTINCT library_id,level,kind,field,shift,bucket >> shift,item_ref,released,added_at,year,search_label
 FROM (` + facetNumberSource(false, " AND item_ref IN ("+numericFacetBatchRefs+")", " AND f.item_ref IN ("+numericFacetBatchRefs+")") + `) source
 CROSS JOIN plugin_facet_number_shift WHERE ` + numericFacetMemberShifts

// FlushNumericFacetInserts indexes staged items and applies one count delta
// per bucket. The normal count triggers still maintain numeric search and
// paging ranks. The writer lock keeps the staging rows private until cleared.
func FlushNumericFacetInserts(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range []string{
		insertNumericFacetBatchMembers,
		`WITH counts AS (
 SELECT library_id,level,kind,field,shift,bucket,COUNT(*) AS n,MIN(search_label) AS label
 FROM plugin_facet_number_member WHERE item_ref IN (` + numericFacetBatchRefs + `)
 GROUP BY library_id,level,kind,field,shift,bucket
), contributions AS (
 SELECT library_id,level,kind,field,s.shift,
        bucket >> CASE WHEN kind IN ` + numericFacetRangeKinds + ` THEN s.shift ELSE 0 END AS bucket,n,label
 FROM counts c CROSS JOIN plugin_facet_number_shift s
 WHERE s.shift=c.shift OR kind IN ` + numericFacetRangeKinds + `
) ` + numericFacetCountInsert + `
 SELECT library_id,level,kind,field,shift,bucket,SUM(n),CASE WHEN shift=0 THEN MIN(label) ELSE '' END
 FROM contributions WHERE true GROUP BY library_id,level,kind,field,shift,bucket
 ON CONFLICT(library_id,level,kind,field,shift,bucket) DO UPDATE SET cnt=plugin_facet_number_count.cnt+excluded.cnt`,
		`DELETE FROM ` + numericFacetBatchTable,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("batch numeric facets: %w", err)
		}
	}
	return nil
}
