package catalog

import (
	"context"

	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/store"
)

type storedEpisodeListProof struct {
	proof   core.PartialEpisodeList
	missing bool
}

// StoredPartialEpisodeLists identifies incomplete regular-season mirrors in a
// batch. Callers may continue within a proven sequence without filling it.
func (c *Catalog) StoredPartialEpisodeLists(ctx context.Context, shows []core.RatingKey) (map[core.RatingKey]*core.PartialEpisodeList, error) {
	proofs, err := c.storedEpisodeListProofs(ctx, shows)
	if err != nil {
		return nil, err
	}
	out := make(map[core.RatingKey]*core.PartialEpisodeList)
	for show, stored := range proofs {
		if stored.missing {
			core.ReportPartialEpisodeList(ctx, show)
			out[show] = &stored.proof
		}
	}
	return out, nil
}

func (c *Catalog) storedEpisodeListProofs(ctx context.Context, shows []core.RatingKey) (map[core.RatingKey]storedEpisodeListProof, error) {
	out := make(map[core.RatingKey]storedEpisodeListProof)
	if len(shows) == 0 || !c.TMDBConfigured() {
		return out, nil
	}
	var canonical []core.RatingKey
	for _, show := range uniqueRatingKeys(shows) {
		if !show.Allocated() {
			canonical = append(canonical, show)
		}
	}
	if len(canonical) == 0 {
		return out, nil
	}
	scope, args := c.keyMembership("s.show_key", false, canonical)
	args = append(args, c.now().Unix())
	rows, err := store.QueryRead(ctx, c.metadataReader(ctx), `SELECT s.show_key,s.season,s.child_count,
		CASE WHEN s.detail=1 AND s.child_count=(SELECT CASE WHEN MIN(e.episode)=1 AND MAX(e.episode)=s.child_count THEN COUNT(*) ELSE 0 END FROM catalog_titles e`+c.indexedBy("catalog_titles_show")+`
			WHERE e.show_key=s.show_key AND e.type='episode' AND e.season=s.season
			AND e.key<5000000000000000)
		THEN 1 ELSE 0 END
		FROM catalog_titles s`+c.indexedBy("catalog_titles_show_seasons")+`
		WHERE `+scope+` AND s.type='season' AND s.season>0 AND s.season<1000 AND s.child_count>0
		AND s.manual_type='' AND s.key<5000000000000000 AND s.released_ts<=?
		ORDER BY s.show_key,s.season`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lastSeason := make(map[core.RatingKey]int)
	for rows.Next() {
		var show core.RatingKey
		var season, count, complete int
		if err := rows.Scan(&show, &season, &count, &complete); err != nil {
			return nil, err
		}
		stored := out[show]
		if stored.proof.SeasonEnds == nil {
			stored.proof = core.PartialEpisodeList{Cause: core.ErrDetailPending, SeasonEnds: make(map[int]int)}
		}
		stored.missing = stored.missing || complete == 0 || season != lastSeason[show]+1
		if complete == 1 {
			stored.proof.SeasonEnds[season] = count
		}
		lastSeason[show] = season
		out[show] = stored
	}
	return out, rows.Err()
}
