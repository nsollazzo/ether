package usenet

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/events"
	"github.com/braedonsaunders/ether/internal/retryafter"
)

const maxAccountCooldown = 24 * time.Hour

var retryDelayPattern = regexp.MustCompile(`(?i)\bretry(?:-after\s*:\s*|\s+(?:after|in)\s+)([0-9]+)(?:\s*(seconds?|secs?|minutes?|mins?|hours?|hrs?))?\b`)

func (p *pool) recordAccountCooldown(err error, dialOnly bool) error {
	var reply *ProtocolError
	if !errors.As(err, &reply) {
		return nil
	}
	message := strings.ToLower(reply.Msg)
	switch reply.Code {
	case http.StatusTooManyRequests:
	case 400, 481, 482, 502:
		if errors.Is(reply, ErrAuthFailed) || errors.Is(reply, ErrConnectionLimit) ||
			(!isRateLimitReply(message) && !strings.Contains(message, "too many")) {
			return nil
		}
	default:
		return nil
	}
	now := p.brk.now()
	delay := 30 * time.Second
	if match := retryDelayPattern.FindStringSubmatch(reply.Msg); len(match) != 0 {
		if parsed, ok := retryafter.Parse(match[1], now, maxAccountCooldown); ok {
			switch unit := strings.ToLower(match[2]); {
			case strings.HasPrefix(unit, "m"):
				parsed = min(parsed*60, maxAccountCooldown)
			case strings.HasPrefix(unit, "h"):
				parsed = min(parsed*3600, maxAccountCooldown)
			}
			delay = max(time.Second, parsed)
		}
	} else if reply.Code != http.StatusTooManyRequests {
		return nil
	}
	name := providerLabel(p.cfg)
	cooldown, started := p.brk.pauseAccount(name, now.Add(delay), dialOnly)
	if started {
		p.log.Warn("Usenet account asked Ether to slow down", "retry_at", cooldown.Until)
		if p.o != nil && p.o.Events != nil {
			_ = p.o.Events.PublishTyped(events.EventProviderQuotaExhausted, events.ProviderQuotaExhaustedPayload{
				ProviderID: p.key, ProviderName: name, Kind: "usenet",
				Metric: "rate_limit", ResetsAt: &cooldown.Until,
			}, events.WithCorrelation(events.Correlation{SourceID: p.key}), events.WithOccurredAt(now))
		}
	}
	return cooldown
}

func (b *breaker) pauseAccount(name string, until time.Time, dialOnly bool) (*core.SourceCooldownError, bool) {
	b.mu.Lock()
	window := &b.rateUntil
	if dialOnly {
		window = &b.dialRateUntil
	}
	started := !b.now().Before(*window)
	// A batch of already admitted dials can all receive the same refusal.
	if (started || !dialOnly) && until.After(*window) {
		*window = until
		b.rateName = name
		b.signalLocked()
	}
	cooldown := b.accountCooldownLocked(*window)
	b.mu.Unlock()
	if started && b.onChange != nil {
		b.onChange()
	}
	return cooldown, started
}

func (b *breaker) accountCooldown() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.now().Before(b.rateUntil) {
		return b.accountCooldownLocked(b.rateUntil)
	}
	return nil
}

func (b *breaker) accountCooldownLocked(until time.Time) *core.SourceCooldownError {
	return &core.SourceCooldownError{Account: b.rateName, Until: until, Cause: ErrProviderBackoff}
}

func (p *pool) reportThrottleImpact(ctx context.Context, err error) {
	var cooldown *core.SourceCooldownError
	if p.o != nil && p.o.Events != nil && errors.As(err, &cooldown) {
		p.o.Events.PublishThrottleImpact(ctx, events.SourceThrottlePayload{
			SourceID: p.key, SourceName: providerLabel(p.cfg), SourceKind: "provider",
		}, cooldown.Until)
	}
}
