package worker

import (
	"testing"
	"time"
)

func TestDomainLimiter(t *testing.T) {
	// Create limiter with QPS = 10 (1 token per 100ms), Burst = 2
	limiter := NewDomainLimiter(10.0, 2)

	// Check isolation: separate host tokens
	hostA := "api.vendor-a.com"
	hostB := "api.vendor-b.com"

	// First two calls for Host A should be allowed (burst = 2)
	if !limiter.Allow(hostA) {
		t.Error("expected first call on Host A to be allowed")
	}
	if !limiter.Allow(hostA) {
		t.Error("expected second call on Host A to be allowed")
	}

	// Third call in rapid succession should be rate-limited
	if limiter.Allow(hostA) {
		t.Error("expected third call on Host A to be rate-limited")
	}

	// Host B should still be allowed (isolated token bucket)
	if !limiter.Allow(hostB) {
		t.Error("expected first call on Host B to be allowed regardless of Host A rate limit")
	}

	// Wait 200ms to recover at least 1 token for Host A (QPS = 10 => 1 token per 100ms)
	time.Sleep(205 * time.Millisecond)

	if !limiter.Allow(hostA) {
		t.Error("expected Host A to recover 1 token and be allowed after sleep")
	}
}
