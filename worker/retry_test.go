package worker

import (
	"testing"
	"time"
)

func TestCalculateBackoff(t *testing.T) {
	// Test attempt 0 (first retry)
	// Base backoff: 5s. Jitter (+/- 20%): +/- 1s.
	// Expected range: [4s, 6s]
	d0 := CalculateBackoff(0)
	if d0 < 4*time.Second || d0 > 6*time.Second {
		t.Errorf("attempt 0 backoff %v out of range [4s, 6s]", d0)
	}

	// Test attempt 1 (second retry)
	// Base backoff: 10s. Jitter (+/- 20%): +/- 2s.
	// Expected range: [8s, 12s]
	d1 := CalculateBackoff(1)
	if d1 < 8*time.Second || d1 > 12*time.Second {
		t.Errorf("attempt 1 backoff %v out of range [8s, 12s]", d1)
	}

	// Test attempt 10 (high retry count)
	// Base backoff: 5s * 2^10 = 5120s = 85.3 minutes. Jitter (+/- 20%): +/- 1024s.
	// Expected range: [4096s, 6144s]
	d10 := CalculateBackoff(10)
	if d10 < 4096*time.Second || d10 > 6144*time.Second {
		t.Errorf("attempt 10 backoff %v out of range [4096s, 6144s]", d10)
	}

	// Test very high attempt to check max delay cap (12 hours)
	// Max delay: 12h = 43200s. Jitter (+/- 20%): +/- 8640s.
	// Expected range: [34560s, 51840s]
	d100 := CalculateBackoff(100)
	if d100 < 34560*time.Second || d100 > 51840*time.Second {
		t.Errorf("attempt 100 backoff %v out of range [34560s, 51840s]", d100)
	}
}
