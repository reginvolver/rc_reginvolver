package worker

import (
	"math/rand"
	"time"
)

// CalculateBackoff calculates the exponential backoff delay with random jitter.
// Base delay is 5s * 2^retryCount, capped at 12 hours.
// Jitter is +/- 20% of the calculated base delay.
func CalculateBackoff(retryCount int) time.Duration {
	// Avoid bit shift overflow
	if retryCount > 13 { // 5 * 2^13 = 40960s (~11.3h), next would overflow 12h cap
		retryCount = 14
	}

	base := 5 * (1 << retryCount)
	if base > 43200 { // 12 hours in seconds
		base = 43200
	}

	jitterRange := float64(base) * 0.2
	
	// Generate random offset in [-jitterRange, +jitterRange]
	// We seed or use global rand (in Go 1.20+ the global generator is auto-seeded)
	r := rand.Float64()*2 - 1.0
	offset := r * jitterRange

	finalSeconds := float64(base) + offset
	return time.Duration(finalSeconds * float64(time.Second))
}
