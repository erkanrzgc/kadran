package github

import (
	"net/http"
	"strconv"
	"time"
)

type RateLimitError struct{ Delay time.Duration }

func (e *RateLimitError) Error() string { return ErrRateLimited.Error() }
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// GitHub süreyi saniye ya da kota yenilenme anı olarak verir.
func rateLimit(h http.Header, now time.Time) error {
	var wait time.Duration
	if secs, err := strconv.ParseInt(h.Get("Retry-After"), 10, 32); err == nil && secs > 0 {
		wait = time.Duration(secs) * time.Second
	}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && (h.Get("X-RateLimit-Remaining") == "0" || wait == 0) {
		wait = max(wait, time.Unix(reset, 0).Sub(now))
	}
	if wait <= 0 {
		return ErrRateLimited
	}
	return &RateLimitError{Delay: wait}
}
