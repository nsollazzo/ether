package core

import (
	"context"
	"sync/atomic"
)

type partialEpisodeListKey struct{}

// WithPartialEpisodeList opts one show into returning held episodes alongside
// a typed error so continuation can prove a successor from the mirror.
func WithPartialEpisodeList(ctx context.Context, show RatingKey) context.Context {
	return context.WithValue(ctx, partialEpisodeListKey{}, show)
}

func AllowsPartialEpisodeList(ctx context.Context, show RatingKey) bool {
	requested, ok := ctx.Value(partialEpisodeListKey{}).(RatingKey)
	return ok && requested == show
}

type partialEpisodeObserverKey struct{}

// ObservePartialEpisodeLists tracks an incomplete mirror anywhere in a row.
func ObservePartialEpisodeLists(ctx context.Context) (context.Context, func() bool) {
	var partial atomic.Bool
	return context.WithValue(ctx, partialEpisodeObserverKey{}, &partial), partial.Load
}

func PartialEpisodeListsObserved(ctx context.Context) bool {
	partial, _ := ctx.Value(partialEpisodeObserverKey{}).(*atomic.Bool)
	return partial != nil && partial.Load()
}

func ReportPartialEpisodeList(ctx context.Context, show RatingKey) {
	if partial, ok := ctx.Value(partialEpisodeObserverKey{}).(*atomic.Bool); ok {
		partial.Store(true)
	}
	ReportPendingEpisodeList(ctx, show)
	ReportHomeWorkPending(ctx)
}

// PartialEpisodeList describes the proof available for a held episode list.
type PartialEpisodeList struct {
	Cause      error
	SeasonEnds map[int]int
	// GroupNext, when present, also requires the viewer's group to name this
	// successor. Missing group entries cannot prove an ordered successor.
	GroupNext map[RatingKey]RatingKey
}

func (p *PartialEpisodeList) Error() string { return p.Cause.Error() }
func (p *PartialEpisodeList) Unwrap() error { return p.Cause }

func (p *PartialEpisodeList) AllowsSuccessor(previous, next RatingKey) bool {
	return next != 0 && p.Successor(next.TMDB(), previous) == next
}

// Successor identifies the only episode that could follow the anchor. The
// caller must still find that key in the held, eligible episodes.
func (p *PartialEpisodeList) Successor(show int64, previous RatingKey) RatingKey {
	season, episode := 1, 1
	if previous != 0 {
		if previous.Kind() != KindEpisode || previous.Allocated() || previous.TMDB() != show ||
			previous.Season() <= 0 || previous.Episode() <= 0 {
			return 0
		}
		season, episode = previous.Season(), previous.Episode()
		if p.SeasonEnds[season] == episode {
			season, episode = season+1, 1
		} else {
			episode++
		}
	}
	if season >= 1000 || episode >= 10000 {
		return 0
	}
	next := EpisodeKey(show, season, episode)
	if p.GroupNext != nil && p.GroupNext[previous] != next {
		return 0
	}
	return next
}
