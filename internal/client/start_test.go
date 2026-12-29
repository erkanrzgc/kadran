package client

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestStartBudget(t *testing.T) {
	spec := &v1.AppSpec{StartSeconds: proto.Uint32(900), StopFirst: proto.Bool(true), Parts: &v1.AppParts{Items: make([]*v1.AppPart, 8)}}
	if got := StartBudget(spec, false); got != 30*time.Minute {
		t.Fatal(got)
	}
	if got := StartBudget(spec, true); got < 8*(10+15+15)*time.Minute {
		t.Fatal(got)
	}
}
