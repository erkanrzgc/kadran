package client

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestStartBudgetDeployCommands(t *testing.T) {
	spec := &v1.AppSpec{}
	base := StartBudget(spec, true)
	for _, pair := range [][2]string{{"pre", ""}, {"", "post"}, {"pre", "post"}} {
		spec.PreDeploy, spec.PostDeploy = pair[0], pair[1]
		extra := 10 * time.Minute
		if pair[0] != "" && pair[1] != "" {
			extra *= 2
		}
		if got := StartBudget(spec, true); got < base+extra {
			t.Errorf("%v: %v", pair, got)
		}
		if got := StartBudget(spec, false); got != base {
			t.Errorf("geri alma: %v", got)
		}
	}
}

func TestStartBudget(t *testing.T) {
	spec := &v1.AppSpec{StartSeconds: proto.Uint32(900), StopFirst: proto.Bool(true), Parts: &v1.AppParts{Items: make([]*v1.AppPart, 8)}}
	if got := StartBudget(spec, false); got != 30*time.Minute {
		t.Fatal(got)
	}
	if got := StartBudget(spec, true); got < 8*(10+15+15)*time.Minute {
		t.Fatal(got)
	}
}
