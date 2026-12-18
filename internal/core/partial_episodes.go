package core

import "context"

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
	if next.Kind() != KindEpisode || next.Allocated() || next.Season() <= 0 || next.Episode() <= 0 {
		return false
	}
	if p.GroupNext != nil && p.GroupNext[previous] != next {
		return false
	}
	if previous == 0 {
		return next.Season() == 1 && next.Episode() == 1
	}
	if previous.Kind() != KindEpisode || previous.Allocated() || previous.TMDB() != next.TMDB() {
		return false
	}
	if previous.Season() == next.Season() {
		return next.Episode() == previous.Episode()+1
	}
	return next.Season() == previous.Season()+1 && next.Episode() == 1 &&
		previous.Episode() > 0 && p.SeasonEnds[previous.Season()] == previous.Episode()
}
