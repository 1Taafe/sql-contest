package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Auth requests carry a small JSON body only; large uploads live elsewhere.
const maxAuthBody = 64 << 10

// decodeLimit decodes a JSON request body with an explicit size limit.
func decodeLimit(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "request_too_large")
		} else {
			fail(w, http.StatusBadRequest, "bad_request")
		}
		return false
	}
	return true
}

// windowLimiter counts requests per key inside a fixed time window.
type windowLimiter struct {
	mu sync.Mutex
	m  map[string]*windowBucket
}

type windowBucket struct {
	count int
	reset time.Time
}

// allow reports whether one more request is allowed for the key.
func (l *windowLimiter) allow(key string, limit int, window time.Duration) (bool, time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*windowBucket{}
	}
	b := l.m[key]
	if b == nil || !now.Before(b.reset) {
		b = &windowBucket{reset: now.Add(window)}
		l.m[key] = b
	}
	if b.count >= limit {
		return false, b.reset.Sub(now)
	}
	b.count++
	return true, 0
}

func (l *windowLimiter) sweep() {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, b := range l.m {
		if !now.Before(b.reset) {
			delete(l.m, k)
		}
	}
}

// failureLimiter tracks consecutive failures per key and blocks the key with
// exponential backoff once the threshold is reached. A successful action
// resets only the key it belongs to (an account), not the shared IP key.
type failureLimiter struct {
	mu sync.Mutex
	m  map[string]*failureState
}

type failureState struct {
	fails int
	until time.Time
	last  time.Time
}

const failureForgetAfter = 24 * time.Hour

func (l *failureLimiter) blocked(key string) time.Duration {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if st := l.m[key]; st != nil && now.Before(st.until) {
		return st.until.Sub(now)
	}
	return 0
}

// fail records a failed attempt and returns the new block duration, if any.
func (l *failureLimiter) fail(key string, threshold int, base, maxDelay time.Duration) time.Duration {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*failureState{}
	}
	st := l.m[key]
	if st == nil {
		st = &failureState{}
		l.m[key] = st
	}
	if now.Sub(st.last) > failureForgetAfter {
		st.fails = 0
		st.until = time.Time{}
	}
	st.last = now
	st.fails++
	if st.fails < threshold {
		return 0
	}
	shift := st.fails - threshold
	if shift > 8 {
		shift = 8
	}
	d := base << uint(shift)
	if d > maxDelay || d <= 0 {
		d = maxDelay
	}
	st.until = now.Add(d)
	return d
}

func (l *failureLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}

func (l *failureLimiter) sweep() {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, st := range l.m {
		if !now.Before(st.until) && now.Sub(st.last) > failureForgetAfter {
			delete(l.m, k)
		}
	}
}

func failTooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int((wait + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	fail(w, http.StatusTooManyRequests, "rate_limited")
}
