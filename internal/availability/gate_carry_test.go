package availability

import (
	"strings"
	"testing"
	"time"

	"github.com/braedonsaunders/ether/internal/catalog"
	"github.com/braedonsaunders/ether/internal/config"
	"github.com/braedonsaunders/ether/internal/core"
)

// Evidence from an indexer that is no longer configured is missing evidence,
// not a rejection: replacing or removing the indexer that opened a title's
// gate must leave the earlier admission carried.
func TestCarriedGateSurvivesRemovedSource(t *testing.T) {
	testCarriedGateSurvivesSourceChange(t, "one", func(feed core.ReleaseFeed) core.ReleaseFeed {
		feed.ID += "-direct"
		return feed
	})
}

func TestCarriedGateSurvivesLegacyFeedGenerationUpgrade(t *testing.T) {
	testCarriedGateSurvivesSourceChange(t, strings.Repeat("a", 64), func(feed core.ReleaseFeed) core.ReleaseFeed {
		feed.Generation = core.ReleaseFeedGenerationPrefix + strings.Repeat("b", 64)
		return feed
	})
}

func testCarriedGateSurvivesSourceChange(t *testing.T, generation string, change func(core.ReleaseFeed) core.ReleaseFeed) {
	t.Helper()
	x := setup(t)
	t.Cleanup(x.s.Close)
	ctx := t.Context()
	x.c.Availability.Monitor = false
	x.c.Availability.Verify = true
	x.c.Availability.MovieMode = config.ModePlayable

	c, err := catalog.New(x.s.db, nil, x.c.Catalog, nil, catalog.WithNow(func() time.Time { return x.now }))
	if err != nil {
		t.Fatal(err)
	}
	x.s.d.Catalog = c

	movie := x.cat.titles[core.MovieKey(1)]
	if err := c.UpsertTitle(ctx, movie, true); err != nil {
		t.Fatal(err)
	}
	old := x.f.sources[0]
	old.Generation = generation
	x.f.sources = []core.ReleaseFeed{old}
	oldPolicy := x.s.currentGatePolicy()
	if err := x.s.openGate(ctx, oldPolicy, movie.Key, old.ID, x.now.Unix()); err != nil {
		t.Fatal(err)
	}
	release := x.release("old")
	release.Name = movie.Title
	if err := x.s.remember(ctx, old, movie, release, x.s.policy()); err != nil {
		t.Fatal(err)
	}

	x.f.sources = []core.ReleaseFeed{change(old)}
	newPolicy := x.s.currentGatePolicy()
	if newPolicy == oldPolicy {
		t.Fatal("the source change did not change the policy hash")
	}

	assertVisible := func(when string) {
		t.Helper()
		if got := x.s.FilterDiscovery(ctx, []core.Title{movie}); len(got) != 1 {
			t.Fatalf("%s: detail hid the carried admission", when)
		}
	}
	assertVisible("after the indexer change")
	if err := x.s.Cycle(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := x.s.reviewCarriedGates(ctx); err != nil {
		t.Fatal(err)
	}
	var closed int
	if err := x.s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM availability_gate WHERE policy=? AND rating_key=? AND closed=1`,
		newPolicy, int64(movie.Key)).Scan(&closed); err != nil {
		t.Fatal(err)
	}
	if closed != 0 {
		t.Fatal("carry review closed the gate without current evidence")
	}
	assertVisible("after the carry review")
}
