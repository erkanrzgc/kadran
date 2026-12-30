package gitclient

import (
	"github.com/erkanrzgc/kadran/internal/githost"
	"strings"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestRetryInfoOnly(t *testing.T) {
	st, err := status.New(codes.ResourceExhausted, leak).WithDetails(&errdetails.ErrorInfo{Reason: leak}, &errdetails.RetryInfo{RetryDelay: durationpb.New(10 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	got := status.Convert(mapError(st.Err(), githost.GitHub))
	if len(got.Details()) != 1 || strings.Contains(got.String(), leak) {
		t.Fatal(got)
	}
	retry, ok := got.Details()[0].(*errdetails.RetryInfo)
	if !ok || retry.GetRetryDelay().AsDuration() != 10*time.Minute {
		t.Fatal(got)
	}
}
