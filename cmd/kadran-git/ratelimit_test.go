package main

import (
	"github.com/erkanrzgc/kadran/internal/github"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/status"
	"testing"
	"time"
)

func TestRateLimitToRetryInfo(t *testing.T) {
	got := status.Convert(statusFor(&github.RateLimitError{Delay: 9 * time.Minute}))
	if len(got.Details()) != 1 {
		t.Fatal(got)
	}
	info, ok := got.Details()[0].(*errdetails.RetryInfo)
	if !ok || info.GetRetryDelay().AsDuration() != 9*time.Minute {
		t.Fatal(got)
	}
}
