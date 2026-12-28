package autodeploy

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestRetryAfter(t *testing.T) {
	for delay, want := range map[time.Duration]time.Duration{
		0: 5 * time.Minute, 12 * time.Minute: 12 * time.Minute, 72 * time.Hour: time.Hour,
	} {
		st, err := status.New(codes.ResourceExhausted, "limit").WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(delay)})
		if err != nil {
			t.Fatal(err)
		}
		if got := retryDelay(st.Err()); got != want {
			t.Fatalf("delay %v: got %v, want %v", delay, got, want)
		}
	}
}

func TestBuildHeartbeatStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		n := 0
		l := Loop{beat: func() { n++ }}
		stop := l.heartbeat(ctx)
		time.Sleep(5*Interval + time.Second)
		synctest.Wait()
		if n != 5 {
			t.Fatal(n)
		}
		stop()
		time.Sleep(2 * Interval)
		synctest.Wait()
		if n != 5 {
			t.Fatal(n)
		}
	})
}
