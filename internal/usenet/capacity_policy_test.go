package usenet

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/braedonsaunders/ether/internal/config"
	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/usenet/nntptest"
)

// Provider reply vocabulary is independent of the status code: the same
// capacity failure is delivered at greeting, AUTHINFO USER, or AUTHINFO PASS.
func TestProviderCapacityPolicy(t *testing.T) {
	t.Run("reply vocabulary", func(t *testing.T) {
		for _, tc := range []struct {
			msg   string
			limit bool
			auth  bool
			rate  bool
		}{
			{msg: "max number of simultaneous connections", limit: true},
			{msg: "max number of simultaneous IP addresses reached", limit: true},
			{msg: "Too many connections", limit: true},
			{msg: "Maximum number of connections exceeded", limit: true},
			{msg: "Connection limit reached", limit: true},
			{msg: "Too many simultaneous connections", limit: true},
			{msg: "Account ALREADY LOGGED IN", limit: true},
			{msg: "Account in use", limit: true},
			{msg: "Maximum sessions exceeded", limit: true},
			{msg: "Simultaneous sessions exceeded", limit: true},
			{msg: "Service unavailable: too many connections", limit: true},
			{msg: "Service unavailable: connection limit (20) reached", limit: true},
			{msg: "All 50 connections are in use", limit: true},
			{msg: "Concurrent connections exceeded", limit: true},
			{msg: "Simultaneous connections exceeded", limit: true},
			{msg: "Connections exceeded", limit: true},
			{msg: "No connections available", limit: true},
			{msg: "Account already in use", limit: true},
			{msg: "Too many logins", limit: true},
			{msg: "Too many users", limit: true},
			{msg: "Too many clients", limit: true},
			{msg: "Too many connections for this password", limit: true},
			{msg: "Authentication failed: too many connections", limit: true},
			{msg: "Authentication failed: connection limit (10) reached", limit: true},
			{msg: "Authentication rejected: max connections exceeded", limit: true},
			{msg: "Login failed: account already in use", limit: true},
			{msg: "Simultaneous connections limit reached", limit: true},
			{msg: "Max allowed connections reached", limit: true},
			{msg: "Connection slots are full", limit: true},
			{msg: "Already connected from another IP address", limit: true},
			{msg: "Multiple IP addresses not allowed", limit: true},
			{msg: "Connection rate limit: max 10 connections", limit: true},
			{msg: "Connection rate limit exceeded", limit: true},
			{msg: "Throttled: max 10 connections", limit: true},
			{msg: "Too many login attempts, retry in 60 seconds", rate: true},
			{msg: "Authentication failed: rate limit exceeded", auth: true},
			{msg: "Rate limit exceeded for this credential", rate: true},
			{msg: "Authentication failed", auth: true},
			{msg: "Invalid username or password", auth: true},
			{msg: "Authentication failed, closing connection", auth: true},
			{msg: "Authentication failed: max 3 attempts per connection", auth: true},
			{msg: "Max 3 attempts per connection"},
			{msg: "Too many failed login attempts", auth: true},
			{msg: "Authentication commands issued out of sequence"},
		} {
			for _, code := range []int{400, 481, 482, 502} {
				err := &ProtocolError{Cmd: "AUTHINFO PASS", Code: code, Msg: tc.msg}
				if isDialCapacityReply(err) != tc.limit {
					t.Errorf("%v: wrong capacity classification", err)
				}
				wantAuth := tc.auth || !tc.limit && !tc.rate && (code == 481 || code == 482)
				if errors.Is(err, ErrAuthFailed) != wantAuth {
					t.Errorf("%v: wrong credential classification", err)
				}
				if tc.rate && !errors.Is(err, ErrServiceUnavailable) {
					t.Errorf("%v: want a temporary service refusal", err)
				}
			}
		}
	})
	t.Run("generic 502 replies carry no capacity evidence", func(t *testing.T) {
		for _, msg := range []string{"", "server busy", "access denied", "rate limit exceeded", "temporarily offline"} {
			err := &ProtocolError{Cmd: "greeting", Code: 502, Msg: msg}
			if isDialCapacityReply(err) || !errors.Is(err, ErrServiceUnavailable) {
				t.Errorf("%v: want service refusal without capacity evidence", err)
			}
		}
	})
	t.Run("simultaneous IP refusal enters backoff without credential lockout", func(t *testing.T) {
		s := nntptest.Start(t, nntptest.Options{Username: "user", Password: "pass"})
		s.SetFault(func(cmd, arg string) nntptest.Fault {
			if cmd == "AUTHINFO" && arg == "PASS pass" {
				return nntptest.Fault{Code: 481, Text: "max number of simultaneous IP addresses reached"}
			}
			return nntptest.Fault{}
		})
		cfg := s.Provider("p", 4)
		f := newFetcher(t, []config.UsenetProvider{cfg}, Options{
			MinIdle: -1,
			limits:  limitTiming{refusalPause: time.Millisecond, backoffMin: time.Millisecond},
		})
		p := poolFor(t, f, "p")
		_, err := p.get(context.Background(), core.PriorityLive)
		if !errors.Is(err, ErrConnectionLimit) || errors.Is(err, ErrAuthFailed) {
			t.Fatalf("unexpected error classification: %v", err)
		}
		st := p.stats()
		if st.State != StateBackoff || !strings.Contains(st.LastError, "simultaneous IP addresses") {
			t.Fatalf("expected backoff state with IP error, got %+v", st)
		}
	})
	t.Run("connection limit with zero established connections enters backoff", func(t *testing.T) {
		s := nntptest.Start(t, nntptest.Options{Username: "user", Password: "pass"})
		s.SetFault(func(cmd, arg string) nntptest.Fault {
			if cmd == "AUTHINFO" && arg == "PASS pass" {
				return nntptest.Fault{Code: 481, Text: "max number of simultaneous connections"}
			}
			return nntptest.Fault{}
		})
		cfg := s.Provider("p", 4)
		f := newFetcher(t, []config.UsenetProvider{cfg}, Options{
			MinIdle: -1,
			limits:  limitTiming{refusalPause: time.Millisecond, backoffMin: time.Millisecond},
		})
		p := poolFor(t, f, "p")
		_, err := p.get(context.Background(), core.PriorityLive)
		if !errors.Is(err, errAtLimit) || errors.Is(err, ErrAuthFailed) {
			t.Fatalf("unexpected error: %v", err)
		}
		st := p.stats()
		if st.State != StateBackoff || st.LiveConnections != 0 {
			t.Fatalf("expected backoff state when 0 connections can be established, got %+v", st)
		}
	})
	t.Run("shrink and recovery", func(t *testing.T) {
		s := nntptest.Start(t, nntptest.Options{Username: "user", Password: "pass"})
		cfg := s.Provider("p", 4)
		f := newFetcher(t, []config.UsenetProvider{cfg}, Options{MinIdle: -1, limits: limitTiming{widen: time.Hour}})
		p := poolFor(t, f, "p")
		ctx := context.Background()
		c, err := p.get(ctx, core.PriorityLive)
		if err != nil {
			t.Fatal(err)
		}
		s.SetFault(func(cmd, arg string) nntptest.Fault {
			if cmd == "AUTHINFO" && arg == "PASS pass" {
				return nntptest.Fault{Code: 481, Text: "max number of simultaneous connections"}
			}
			return nntptest.Fault{}
		})
		if err := p.sem.Acquire(ctx, core.PriorityLive); err != nil {
			t.Fatal(err)
		}
		_, err = p.dialNew(ctx, 0)
		p.sem.Release(core.PriorityLive)
		if !errors.Is(err, errAtLimit) || errors.Is(err, ErrAuthFailed) {
			t.Fatalf("capacity dial: %v", err)
		}
		if st := p.stats(); st.State != StateOK || st.MaxConnections != 1 || !st.LimitLearned {
			t.Fatalf("pool did not keep its working connection: %+v", st)
		}
		p.put(c, core.PriorityLive)
		s.SetFault(nil)
		p.mu.Lock()
		p.widenLocked(time.Now().Add(2 * time.Hour))
		p.mu.Unlock()
		p.applySize()
		c, err = p.get(ctx, core.PriorityLive)
		if err != nil {
			t.Fatal(err)
		}
		second, err := p.get(ctx, core.PriorityLive)
		if err != nil {
			t.Fatal(err)
		}
		p.put(second, core.PriorityLive)
		p.put(c, core.PriorityLive)
		if st := p.stats(); st.State != StateOK || st.MaxConnections != 2 || st.LiveConnections != 2 {
			t.Fatalf("capacity did not recover: %+v", st)
		}
	})
	t.Run("manual test unlocks saved credentials only", func(t *testing.T) {
		s := nntptest.Start(t, nntptest.Options{Username: "user", Password: "pass"})
		cfg := s.Provider("p", 2)
		f := newFetcher(t, []config.UsenetProvider{cfg}, Options{MinIdle: -1})
		p := poolFor(t, f, "p")
		p.brk.authFailure(&ProtocolError{Code: 481, Msg: "authentication failed"})
		// Valid draft credentials for another account must not unlock this one.
		s.SetCredentials("draft", "pass")
		draft := cfg
		draft.Username = "draft"
		if err := f.TestProvider(context.Background(), draft); err != nil {
			t.Fatal(err)
		}
		if p.brk.authDisabled() == nil {
			t.Fatal("testing draft credentials unlocked the saved account")
		}
		s.SetCredentials("user", "pass")
		if err := f.TestProvider(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
		if p.brk.authDisabled() != nil {
			t.Fatal("manual login did not immediately unlock saved credentials")
		}
	})
	// Preserve the existing adaptive-capacity invariants with jitter enabled.
	t.Run("unknown limit recovery", TestUnknownLimitWidensOnePerInterval)
	t.Run("repeated capacity refusals back off", TestRefusedWidenBacksOffExponentially)
	t.Run("credential retry cadence", TestBreakerAuthBackoffDoublesToCap)
}

func TestDialRateLimitPreservesEstablishedSockets(t *testing.T) {
	now := time.Now()
	p := &pool{log: slog.Default(), brk: newBreaker(time.Second, time.Minute, 3, func() time.Time { return now })}
	for _, reply := range []*ProtocolError{
		{Code: 502, Msg: "Rate limit exceeded"},
		{Code: 502, Msg: "Throttled: max 10 connections, retry in 60 seconds"},
		{Code: 481, Msg: "Authentication failed, too many login attempts, retry in 60 seconds"},
	} {
		if err := p.recordAccountCooldown(reply, true); err != nil {
			t.Errorf("%v unexpectedly requested a cooldown: %v", reply, err)
		}
	}

	reply := &ProtocolError{Code: 481, Msg: "Too many login attempts, retry in 60 seconds"}
	until := now.Add(time.Minute)
	if got := core.SourceRetryAt(p.recordAccountCooldown(reply, true)); !got.Equal(until) {
		t.Fatalf("dial cooldown until %v, want %v", got, until)
	}
	now = now.Add(time.Second)
	if got := core.SourceRetryAt(p.recordAccountCooldown(reply, true)); !got.Equal(until) {
		t.Errorf("overlapping refusal extended the cooldown to %v", got)
	}
	if err := p.brk.idleAllowed(); err != nil {
		t.Errorf("established socket was blocked: %v", err)
	}
	if err := p.brk.accountCooldown(); err != nil {
		t.Errorf("account was blocked: %v", err)
	}
	if ready, _, _, _, _ := p.brk.backoffWait(true); !ready {
		t.Error("idle socket was unavailable during a dial cooldown")
	}
	if _, err := p.brk.admit(); !core.SourceRetryAt(err).Equal(until) {
		t.Errorf("dial cooldown was not enforced: %v", err)
	}
	now = until
	if _, err := p.brk.admit(); err != nil {
		t.Errorf("dial still blocked after cooldown: %v", err)
	}
}

func TestStatedLimitBackoffAcrossConcurrentCheckouts(t *testing.T) {
	s := nntptest.Start(t, nntptest.Options{Username: "user", Password: "pass"})
	var refusals atomic.Int32
	s.SetFault(func(cmd, arg string) nntptest.Fault {
		if cmd == "AUTHINFO" && arg == "PASS pass" {
			refusals.Add(1)
			return nntptest.Fault{Code: 481, Text: "Authentication failed: connection limit (10) reached"}
		}
		return nntptest.Fault{}
	})
	f := newFetcher(t, []config.UsenetProvider{s.Provider("p", 10)}, Options{
		MinIdle: -1, BackoffMin: time.Minute, BackoffMax: time.Minute,
		limits: limitTiming{refusalPause: time.Millisecond},
	})
	p := poolFor(t, f, "p")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := make(chan struct{})
	results := make(chan error, 3)
	for range cap(results) {
		go func() {
			<-start
			// Each caller dials once, so no individual retry counter can trip backoff.
			if err := p.sem.Acquire(ctx, core.PriorityLive); err != nil {
				results <- err
				return
			}
			defer p.sem.Release(core.PriorityLive)
			_, err := p.dialConn(ctx, 0, false, false, core.PriorityLive)
			results <- err
		}()
	}
	close(start)
	for range cap(results) {
		if err := <-results; !errors.Is(err, errAtLimit) {
			t.Errorf("dial error = %v, want a capacity refusal", err)
		}
	}
	st := p.stats()
	if refusals.Load() != 3 || st.State != StateBackoff || st.MaxConnections != 9 || st.LiveConnections != 0 {
		t.Fatalf("after %d refusals, want backoff with a learned cap of 9 and no sockets: %+v", refusals.Load(), st)
	}
}

func TestGrowingShareWakesCloseWaiters(t *testing.T) {
	p := newPool("p", config.UsenetProvider{Connections: 4}, &Options{}, slog.Default(), 0, nil)
	t.Cleanup(p.cancel)
	p.setShare(1)
	wait := make(chan struct{})
	p.mu.Lock()
	p.limit.closeWake = wait
	p.mu.Unlock()

	if !p.setShare(2) {
		t.Fatal("share did not grow")
	}
	select {
	case <-wait:
	default:
		t.Fatal("share grew without waking close waiters")
	}
}
