package sessions

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/frontend"
	"github.com/braedonsaunders/ether/internal/store"
)

func TestStartupRecoveryUsesOnlyTheFailedSource(t *testing.T) {
	for _, client := range []struct {
		protocol frontend.Protocol
		product  string
	}{
		{"plex", "Plex for Amazon FireTV"},
		{"plex", "Plex for Apple TV"},
		{"plex", "Plex for Apple TV 4K"},
		{"jellyfin", "Jellyfin"},
		{"emby", "Emby"},
		{"vela", "Vela"},
	} {
		for _, persistence := range []string{"memory", "database"} {
			t.Run(client.product+"/"+persistence, func(t *testing.T) {
				ctx := t.Context()
				deps := BrokerDeps{Now: time.Now}
				if persistence == "database" {
					deps.DB = store.OpenTest(t)
				}
				b := &Broker{deps: deps}
				caps := core.ClientCaps{Product: client.product, MaxHeight: 2160}
				viewer := &core.Viewer{ID: 7}
				device := core.Device{ID: "fire-cube"}
				episode := core.EpisodeKey(19, 1, 1)
				info := core.MediaInfo{Container: "mkv", BitrateKbps: 14701, Streams: []core.StreamInfo{
					{Type: "video", Codec: "h264", Width: 1920, Height: 1080},
				}}
				failedSource := &core.PlaySession{ID: "old-play", Key: episode, Info: info,
					Source: &revisionSource{id: "first-release", name: "episode.mkv", size: 1024}}
				binding := &brokerSession{public: frontend.Session{Protocol: client.protocol, ViewerID: viewer.ID, Device: device, Item: episode}, caps: caps}
				// Simulate an observation created by the previous device-wide policy.
				b.rememberStartupVideoFailure(ctx, binding, "", startupAVCEncode, 1080, "test observation")
				tryRecovery := func(ps *core.PlaySession) (frontend.PlanRequest, bool) {
					req := frontend.PlanRequest{Protocol: client.protocol, Viewer: viewer, Device: device, Item: ps.Key, Caps: caps,
						Intent: frontend.PlayIntent{Options: core.DecideOptions{DirectStream: true, Protocol: core.ProtocolHLS}}}
					recovered := b.applyStartupRecovery(ctx, &req, ps, ps.Info, core.Decision{Kind: core.DecisionDirectPlay}, nil)
					return req, recovered
				}
				if req, recovered := tryRecovery(failedSource); recovered || !req.Intent.Options.DirectStream {
					t.Fatalf("legacy observation changed Original playback: %+v", req)
				}

				prefix := startupFailurePrefix(failedSource)
				b.rememberStartupVideoFailure(ctx, binding, prefix, startupAVCEncode, 1080, "test observation")
				retry := *failedSource
				retry.ID = "new-play"
				if req, recovered := tryRecovery(&retry); !recovered || !req.Caps.StartupAVC ||
					req.Caps.MaxHeight != 720 || req.Caps.MaxBitrateKbps != 4000 {
					t.Fatalf("same source lost its compatibility retry: %+v", req)
				}
				nextEpisode := retry
				nextEpisode.Key = core.EpisodeKey(19, 1, 2)
				replacement := retry
				replacement.Source = &revisionSource{id: "other-release", name: "episode.mkv", size: 2048}
				for _, ps := range []*core.PlaySession{&nextEpisode, &replacement} {
					if req, recovered := tryRecovery(ps); recovered || !req.Intent.Options.DirectStream ||
						req.Caps.MaxHeight != 2160 || req.Caps.MaxBitrateKbps != 0 {
						t.Fatalf("a different source inherited the compatibility retry: %+v", req)
					}
				}
				key := deviceKey{viewer: viewer.ID, protocol: client.protocol, device: device.ID}
				if got := b.startupVideoFailuresForVersion(ctx, key, "", ""); len(got) != 1 || got[startupAVCEncode] != 1080 {
					t.Fatalf("device-wide policy read scoped evidence: %v", got)
				}
			})
		}
	}
}

func TestPlexFireTVLoaderTransitionDoesNotRecordStartupFailure(t *testing.T) {
	ctx := t.Context()
	caps := core.ClientCaps{Product: "Plex for Android (TV)", Model: "AFTR"}
	ps := &core.PlaySession{ID: "play", Key: core.EpisodeKey(19, 1, 1), BytesServed: 1024,
		Experience: &core.PlayExperience{Requested: true},
		Info:       core.MediaInfo{Streams: []core.StreamInfo{{Type: "video", Codec: "h264", Width: 1920, Height: 1080}}}}
	device := core.Device{ID: "fire-cube"}
	binding := &brokerSession{
		public: frontend.Session{ID: "plex-session", Protocol: "plex", Item: ps.Key, ViewerID: 7, Device: device, StartedAt: time.Now()},
		playID: ps.ID, caps: caps, opts: core.DecideOptions{DirectPlay: true, DirectStream: true},
		decision: core.Decision{Kind: core.DecisionRemux, VideoCopy: true},
	}
	b := &Broker{deps: BrokerDeps{Now: time.Now, Playback: &fakePlayback{sessions: map[string]*core.PlaySession{ps.ID: ps}}},
		sessions: map[string]*brokerSession{binding.public.ID: binding}}
	start := frontend.PlanRequest{Protocol: "plex", Viewer: &core.Viewer{ID: 7}, Item: ps.Key, Device: device, Caps: caps,
		Intent: frontend.PlayIntent{Options: core.DecideOptions{DirectStream: true}}}
	key := deviceKey{viewer: 7, protocol: "plex", device: device.ID}
	prefix := startupFailurePrefix(ps)
	b.noteClientStartupRetry(start, ps, binding.public.ID)
	b.saveStartupRetryFailure(ctx, binding)
	if got := b.startupVideoFailuresForVersion(ctx, key, prefix, ""); len(got) != 0 {
		t.Fatalf("ordinary loader transition counted as a failure: %v", got)
	}

	binding.decision.Kind = core.DecisionDirectPlay
	retry := b.noteClientStartupRetry(start, ps, binding.public.ID)
	if retry == nil || retry.codec != "h264" {
		t.Fatalf("retry after serving a file header lost its failure evidence: %+v", retry)
	}
	if got := b.startupVideoFailuresForVersion(ctx, key, prefix, ""); len(got) != 0 {
		t.Fatalf("retry admission saved a failure before stop: %v", got)
	}
	ps.StartupMediaServed = true
	b.saveStartupRetryFailure(ctx, binding)
	if got := b.startupVideoFailuresForVersion(ctx, key, prefix, ""); len(got) != 0 {
		t.Fatalf("stop saved a startup failure after video delivery: %v", got)
	}
}

func TestStartupDeliveryDoesNotTeachShieldDecoderLimits(t *testing.T) {
	for _, tc := range []struct {
		name       string
		firstMedia time.Duration
		slowSource bool
		failovers  int
		superseded bool
		explicit   bool
		wantStored bool
	}{
		{name: "slow first segment despite client error", firstMedia: 4215 * time.Millisecond, explicit: true},
		{name: "slow first segment followed by a stop", firstMedia: 4215 * time.Millisecond},
		{name: "source slower than playback", firstMedia: time.Second, slowSource: true, explicit: true},
		{name: "source failover", firstMedia: time.Second, failovers: 1, explicit: true},
		{name: "superseded binding", firstMedia: time.Second, superseded: true},
		{name: "stop before media"},
		{name: "stall after timely media", firstMedia: time.Second, wantStored: true},
		{name: "explicit decoder failure before media", explicit: true, wantStored: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			ps := &core.PlaySession{
				ID: "play", Key: core.MovieKey(7), StartedAt: now.Add(-14 * time.Second),
				StartupDeliveryInterrupted: tc.slowSource, Failovers: tc.failovers,
				Info: core.MediaInfo{Streams: []core.StreamInfo{{Type: "video", Codec: "hevc", Width: 3840, Height: 2160}}},
			}
			if tc.firstMedia > 0 {
				ps.StartupMediaServed = true
				ps.FirstStartupMediaAt = ps.StartedAt.Add(tc.firstMedia)
			}
			b := &Broker{
				deps: BrokerDeps{Now: func() time.Time { return now },
					Playback: &fakePlayback{sessions: map[string]*core.PlaySession{ps.ID: ps}}},
				owners: NewPlaybackOwners(),
			}
			key := deviceKey{viewer: 7, protocol: "plex", device: "shield"}
			binding := &brokerSession{
				public: frontend.Session{ID: "session", Protocol: key.protocol, ViewerID: key.viewer, Device: core.Device{ID: key.device}, Item: ps.Key},
				playID: ps.ID, playbackID: "original", clientID: "shield",
				decision: core.Decision{Kind: core.DecisionRemux, VideoCopy: true},
			}
			b.owners.BindFor(binding.ownerSurface(), key.viewer, binding.clientID, ps.Key, binding.playbackID, ps.ID, true, now)
			if tc.superseded {
				b.owners.BindFor(binding.ownerSurface(), key.viewer, binding.clientID, ps.Key, "replacement", "other-play", true, now)
			}
			if tc.explicit {
				b.notePlayerStartupVideoFailure(t.Context(), binding, false)
			} else {
				b.noteStartupVideoFailure(t.Context(), binding)
			}
			got := b.startupVideoFailuresForVersion(t.Context(), key, startupFailurePrefix(ps), "")
			if (got["hevc"] == 2160) != tc.wantStored {
				t.Fatalf("startup observations = %v, want HEVC 2160 stored = %v", got, tc.wantStored)
			}
		})
	}
}

func TestStartupFailureLifetimeAndDeclaration(t *testing.T) {
	for _, persistent := range []bool{false, true} {
		name := "memory"
		if persistent {
			name = "database"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			now := time.Now()
			var logs bytes.Buffer
			deps := BrokerDeps{Now: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(&logs, nil))}
			if persistent {
				deps.DB = store.OpenTest(t)
			}
			b := &Broker{deps: deps}
			item := core.MovieKey(7)
			key := deviceKey{viewer: 7, protocol: "jellyfin", device: "device"}
			viewer := &core.Viewer{ID: key.viewer}
			device := core.Device{ID: key.device}
			caps := core.ClientCaps{Version: "8.5.12", VideoCodecs: []string{"h264", "hevc"}}
			binding := &brokerSession{public: frontend.Session{Protocol: key.protocol, ViewerID: key.viewer, Device: device}, caps: caps}
			ps := &core.PlaySession{ID: "play", Info: core.MediaInfo{Streams: []core.StreamInfo{{Type: "video", Codec: "h264", Width: 1920, Height: 1080}}}}
			prefix := startupFailurePrefix(ps)
			b.storePlayCaps(ctx, key.viewer, key.protocol, key.device, caps)
			b.rememberStartupVideoFailure(ctx, binding, prefix, startupAVCEncode, 1080, "test observation")
			req := frontend.PlanRequest{Viewer: viewer, Protocol: key.protocol, Device: device, Item: item, Caps: caps}
			req.Intent.Options.UserSelectedQuality = true
			if b.applyStartupRecovery(ctx, &req, ps, ps.Info, core.Decision{Kind: core.DecisionDirectPlay}, nil) {
				t.Fatal("remembered failure overrode explicit playback quality")
			}
			req.Intent.Options.UserSelectedQuality = false
			req.Intent.Options.QualityPinned = true // a routine MediaBrowser bitrate limit
			if !b.applyStartupRecovery(ctx, &req, ps, ps.Info, core.Decision{Kind: core.DecisionDirectPlay}, nil) {
				t.Fatal("routine bitrate limit disabled automatic startup recovery")
			}
			if got := b.startupVideoFailuresForVersion(ctx, key, prefix, caps.Version); got[startupAVCEncode] != 1080 {
				t.Fatalf("missing current failure: %v", got)
			}
			now = now.Add(24*time.Hour + time.Second)
			if got := b.startupVideoFailuresForVersion(ctx, key, prefix, caps.Version); len(got) != 0 {
				t.Fatalf("expired failure survived: %v", got)
			}
			b.rememberStartupVideoFailure(ctx, binding, prefix, startupAVCEncode, 1080, "test observation")
			now = now.Add(time.Second)
			b.clearStartupVideoFailure(ctx, binding, prefix+startupAVCEncode, 720, now)
			if got := b.startupVideoFailuresForVersion(ctx, key, prefix, caps.Version); got[startupAVCEncode] != 1080 {
				t.Fatalf("lower-quality success cleared the failure: %v", got)
			}
			b.clearStartupVideoFailure(ctx, binding, prefix+startupAVCEncode, 1080, now)
			if got := b.startupVideoFailuresForVersion(ctx, key, prefix, caps.Version); len(got) != 0 {
				t.Fatalf("successful playback left failure: %v", got)
			}
			for message, want := range map[string]int{
				"Startup video failure stored": 2, "Startup video failure expired": 1, "Startup video failure cleared": 1,
			} {
				if got := strings.Count(logs.String(), message); got != want {
					t.Fatalf("log %q occurred %d times, want %d", message, got, want)
				}
			}
			b.rememberStartupVideoFailure(ctx, binding, prefix, startupAVCEncode, 1080, "test observation")
			b.refreshStartupClientVersion(ctx, key.viewer, key.protocol, key.device, "8.5.13")
			if got := b.startupVideoFailuresForVersion(ctx, key, prefix, "8.5.13"); len(got) != 0 {
				t.Fatalf("updated app inherited a failure: %v", got)
			}
			caps.Version = "8.5.13"
			binding.caps = caps
			b.rememberStartupVideoFailure(ctx, binding, prefix, startupAVCEncode, 1080, "test observation")
			caps.VideoCodecs = []string{"h264"}
			b.storePlayCaps(ctx, key.viewer, key.protocol, key.device, caps)
			if got := b.startupVideoFailuresForVersion(ctx, key, prefix, caps.Version); len(got) != 0 {
				t.Fatalf("changed decoder declaration inherited a failure: %v", got)
			}
		})
	}
}

func TestVelaExplicitStartupFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		retry bool
		bytes int64
		want  bool
	}{
		{name: "decoder report", want: true},
		{name: "decoder report after a large header", bytes: 5 << 20, want: true},
		{name: "retry after headers uses an attempt-local fallback", retry: true, bytes: 1024},
		{name: "retry before delivery", retry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			info := core.MediaInfo{Container: "mp4", Duration: time.Hour, Streams: []core.StreamInfo{
				{Type: "video", Codec: "h264", Width: 1920, Height: 1080},
				{Type: "audio", Codec: "aac", Index: 1, Channels: 2},
			}}
			playback := &qualityFixturePlayback{
				consumerHLSPlayback: &consumerHLSPlayback{
					fakePlayback: &fakePlayback{sessions: map[string]*core.PlaySession{}, limit: 2},
					source:       &revisionSource{Reader: bytes.NewReader(make([]byte, 1024)), id: "local:vela", name: "sample.mp4", size: 1024},
				},
				info: info,
			}
			encoder := &fakeMediaTranscoder{sessions: map[string]*fakeMediaSession{}}
			active := func(_ context.Context, id int64) (*core.Viewer, error) { return &core.Viewer{ID: id}, nil }
			bus := NewEventBus(nil, active)
			defer bus.Close()
			b, err := NewBroker(BrokerDeps{
				SurfacePolicy: testSessionPolicy, Playback: playback, Transcoder: encoder, Events: bus,
				ActiveViewer: active, Progress: &fakeProgress{},
				CanPlay:      func(*core.Viewer, bool, time.Time) bool { return true },
				BitrateLimit: func(*core.Viewer) int { return 0 },
				OnTimeline:   func(*core.Viewer, core.RatingKey, time.Duration, time.Duration, string) {},
				Lookup: func(_ context.Context, _ *core.Viewer, _ core.Device, key core.RatingKey) (*core.Title, error) {
					return &core.Title{Key: key}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close(context.Background())
			viewer := &core.Viewer{ID: 7}
			device := core.Device{ID: "vela-device"}
			plan, err := b.Plan(ctx, frontend.PlanRequest{Viewer: viewer, Device: device, Protocol: "vela", Item: core.MovieKey(7),
				Intent: frontend.PlayIntent{Options: core.DecideOptions{DirectPlay: true, DirectStream: true}}})
			if err != nil {
				t.Fatal(err)
			}
			session, err := b.Open(ctx, frontend.OpenRequest{Viewer: viewer, Device: device, Protocol: "vela", PlanID: plan.ID})
			if err != nil {
				t.Fatal(err)
			}
			binding := b.sessions[session.ID]
			ps := playback.sessions[binding.playID]
			ps.BytesServed = tc.bytes
			access := frontend.SessionAccess{Viewer: viewer, Device: device, Protocol: "vela"}
			if tc.retry {
				binding.format = frontend.StreamHLS
				binding.decision = core.Decision{Kind: core.DecisionRemux, VideoCopy: true, AudioCopy: true}
				_, err := b.StartStream(ctx, access, session.ID, frontend.StreamRequest{Format: frontend.StreamHLS, StartupRetry: true})
				if tc.bytes == 0 && !errors.Is(err, core.ErrNotAvailable) {
					t.Fatalf("retry without delivery returned %v", err)
				}
				if tc.bytes > 0 && err != nil {
					t.Fatalf("retry after headers returned %v", err)
				}
			} else if err := b.Report(ctx, access, session.ID, frontend.Timeline{State: "buffering", DecoderError: true}); err != nil {
				t.Fatal(err)
			}
			got := b.startupVideoFailuresForVersion(ctx, deviceKey{viewer: viewer.ID, protocol: "vela", device: device.ID}, startupFailurePrefix(ps), "")
			if (got["h264"] == 1080) != tc.want || !tc.want && len(got) != 0 {
				t.Fatalf("startup failures = %v, want learned = %v", got, tc.want)
			}
		})
	}
}

func TestEncoderStartupFailureSteersNextAutomaticPick(t *testing.T) {
	ctx := t.Context()
	item := core.MovieKey(7)
	info := core.MediaInfo{Streams: []core.StreamInfo{{Type: "video", Codec: "hevc", Width: 3840, Height: 2160}}}
	decision := core.Decision{Kind: core.DecisionTranscode, VideoCodec: "h264", MaxHeight: 2160}
	ps := &core.PlaySession{ID: "play", Key: item, Info: info, DeliveryDecision: &decision}
	viewer := &core.Viewer{ID: 7}
	device := core.Device{ID: "device"}
	binding := &brokerSession{public: frontend.Session{ID: "encoder", Protocol: "jellyfin", ViewerID: viewer.ID, Device: device, Item: item}, playID: ps.ID}
	playback := &fakePlayback{sessions: map[string]*core.PlaySession{ps.ID: ps}}
	b := &Broker{deps: BrokerDeps{Now: time.Now, Playback: playback}, sessions: map[string]*brokerSession{binding.public.ID: binding}}
	req := frontend.PlanRequest{Viewer: viewer, Device: device, Protocol: "jellyfin", Item: item}
	b.NoteEncoderStartupFailure(ctx, binding.public.ID, playback.InputURL("previous-source"))
	if b.applyStartupRecovery(ctx, &req, ps, info, decision, nil) {
		t.Fatal("failure on a replaced input changed automatic playback")
	}
	b.NoteEncoderStartupFailure(ctx, binding.public.ID, playback.InputURL(ps.ID))
	if !b.applyStartupRecovery(ctx, &req, ps, info, decision, nil) || req.Caps.MaxHeight != 1080 {
		t.Fatalf("failed 2160p encode did not steer the next automatic pick: %+v", req.Caps)
	}
}
