package sidecar

import (
	"testing"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestSignInOf(t *testing.T) {
	for _, tt := range []struct {
		acik bool
		p    kadranv1.SessionPolicy
		want signInView
	}{
		{false, kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED, signInView{Policy: "ssh"}},
		{true, kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS, signInView{Policy: "7d"}},
		{true, kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS, signInView{Policy: "8h"}},
		{true, kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED, signInView{Policy: "8h", Upgrade: true}},
	} {
		if got := signInOf(&kadranv1.GetTotpStatusResponse{Enabled: tt.acik, SessionPolicy: tt.p}); got != tt.want {
			t.Errorf("%v %v: %+v", tt.acik, tt.p, got)
		}
	}
}
