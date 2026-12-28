package github

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestRateLimitDelay(t *testing.T) {
	for key, value := range map[string]string{"Retry-After": "126", "X-RateLimit-Reset": "1126"} {
		h := http.Header{}
		h.Set(key, value)
		err := rateLimit(h, time.Unix(1000, 0))
		var limited *RateLimitError
		if !errors.Is(err, ErrRateLimited) || !errors.As(err, &limited) || limited.Delay != 126*time.Second {
			t.Fatal(key, err)
		}
	}
}
