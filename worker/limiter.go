package worker

import (
	"sync"

	"golang.org/x/time/rate"
)

type DomainLimiter struct {
	mu       sync.RWMutex
	limiters map[string]*rate.Limiter
	qps      rate.Limit
	burst    int
}

func NewDomainLimiter(qps float64, burst int) *DomainLimiter {
	return &DomainLimiter{
		limiters: make(map[string]*rate.Limiter),
		qps:      rate.Limit(qps),
		burst:    burst,
	}
}

// Allow returns true if a token was successfully acquired for the host.
func (dl *DomainLimiter) Allow(host string) bool {
	dl.mu.RLock()
	limiter, exists := dl.limiters[host]
	dl.mu.RUnlock()

	if !exists {
		dl.mu.Lock()
		// Double check under write lock
		limiter, exists = dl.limiters[host]
		if !exists {
			limiter = rate.NewLimiter(dl.qps, dl.burst)
			dl.limiters[host] = limiter
		}
		dl.mu.Unlock()
	}

	return limiter.Allow()
}
