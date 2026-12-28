package updates

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type answer struct {
	code     int
	location string
	err      error
	seen     *http.Request
}

func (a *answer) RoundTrip(r *http.Request) (*http.Response, error) {
	a.seen = r
	if a.err != nil {
		return nil, a.err
	}
	return &http.Response{StatusCode: a.code, Header: http.Header{"Location": {a.location}}, Body: io.NopCloser(strings.NewReader("x"))}, nil
}

func TestLatestReadsTheReleaseRedirect(t *testing.T) {
	a := &answer{code: 302, location: "https://github.com/erkanrzgc/kadran/releases/tag/v0.25.0"}
	got, err := latest(context.Background(), a)
	if err != nil || got != "v0.25.0" {
		t.Fatalf("latest = %q, %v", got, err)
	}
	if a.seen.Method != http.MethodHead || a.seen.URL.String() != "https://github.com/erkanrzgc/kadran/releases/latest" {
		t.Errorf("istek %s %s", a.seen.Method, a.seen.URL)
	}
	if deadline, bounded := a.seen.Context().Deadline(); !bounded || time.Until(deadline) > 15*time.Second {
		t.Error("isteğin süre sınırı yok")
	}
	if Page(got) != a.location {
		t.Errorf("Page = %q", Page(got))
	}
}

func TestLatestRefusesAnythingElse(t *testing.T) {
	const tag = "https://github.com/erkanrzgc/kadran/releases/tag/"
	for _, a := range []*answer{
		{err: errors.New("dial tcp 10.0.0.1: refused")},
		{code: 200, location: tag + "v0.25.0"},
		{code: 302},
		{code: 302, location: "https://github.com/erkanrzgc/kadran/releases"},
		{code: 302, location: "https://github.com/someone/kadran/releases/tag/v0.25.0"},
		{code: 302, location: "https://github.com.example.org/erkanrzgc/kadran/releases/tag/v0.25.0"},
		{code: 302, location: "http://github.com/erkanrzgc/kadran/releases/tag/v0.25.0"},
		{code: 302, location: tag + "v0.25"},
		{code: 302, location: tag + "v0.25.0-rc1"},
		{code: 302, location: tag + "v0.25.0?x=1"},
		{code: 302, location: tag + "v0.25.0/../../x"},
		{code: 302, location: tag + "v00.25.0"},
		{code: 302, location: tag + "v99999.0.0"},
	} {
		got, err := latest(context.Background(), a)
		if !errors.Is(err, errUnavailable) || got != "" {
			t.Errorf("%d %q kabul edildi: %q, %v", a.code, a.location, got, err)
		}
	}
}
