package middleware

import (
	"context"
	"math"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type entry struct {
	lim     *rate.Limiter
	perMin  int
	lastUse time.Time
}

// Limiter is an in-memory keyed token-bucket limiter (single instance deployments).
// Each key gets a bucket of perMin tokens refilled continuously.
type Limiter struct {
	mu      sync.Mutex
	entries map[string]*entry
	now     func() time.Time
}

// NewLimiter creates a limiter and starts a janitor that stops when ctx is done.
func NewLimiter(ctx context.Context) *Limiter {
	l := &Limiter{entries: map[string]*entry{}, now: time.Now}
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				l.gc(10 * time.Minute)
			}
		}
	}()
	return l
}

// Allow consumes one token for key. When denied it returns the seconds to wait.
func (l *Limiter) Allow(key string, perMin int) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e, ok := l.entries[key]
	if !ok || e.perMin != perMin {
		e = &entry{lim: rate.NewLimiter(rate.Limit(float64(perMin)/60.0), perMin), perMin: perMin}
		l.entries[key] = e
	}
	e.lastUse = now
	if e.lim.AllowN(now, 1) {
		return true, 0
	}
	res := e.lim.ReserveN(now, 1)
	delay := res.DelayFrom(now)
	res.CancelAt(now)
	return false, int(math.Ceil(delay.Seconds()))
}

func (l *Limiter) gc(idle time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := l.now().Add(-idle)
	for k, e := range l.entries {
		if e.lastUse.Before(cut) {
			delete(l.entries, k)
		}
	}
}
