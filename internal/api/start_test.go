package api

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestStartPolicy(t *testing.T) {
	srv, _ := newDeployServer(t, &fakeExec{})
	spec := testSpec()
	for _, v := range []uint32{1, 29, 901} {
		spec.StartSeconds = proto.Uint32(v)
		if validateAppSpec(spec) == nil {
			t.Errorf("accepted %d", v)
		}
	}
	spec.StartSeconds = proto.Uint32(900)
	spec.StopFirst = proto.Bool(true)
	mustCreateApp(t, srv, spec)
	check := func(n uint32, stop bool) {
		resp, err := srv.GetApp(t.Context(), &v1.GetAppRequest{AppId: spec.AppId})
		if err != nil {
			t.Fatal(err)
		}
		s := resp.App.Spec
		if s.StartSeconds == nil || s.StopFirst == nil || s.GetStartSeconds() != n || s.GetStopFirst() != stop {
			t.Errorf("policy %v", s)
		}
	}
	check(900, true)
	for _, n := range []uint32{901, 30, 0} {
		_, err := srv.UpdateApp(t.Context(), &v1.UpdateAppRequest{AppId: spec.AppId, StartSeconds: proto.Uint32(n), StopFirst: proto.Bool(false)})
		if n == 901 {
			if status.Code(err) != codes.InvalidArgument {
				t.Error(err)
			}
			check(900, true)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		check(n, false)
	}
}
