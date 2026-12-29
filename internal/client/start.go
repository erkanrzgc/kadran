package client

import (
	"time"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// StartBudget, açılış ve gerekirse geri dönüş için ek süre verir.
func StartBudget(spec *v1.AppSpec, build bool) time.Duration {
	seconds := spec.GetStartSeconds()
	if seconds == 0 {
		seconds = 90
	}
	gate := time.Duration(seconds) * time.Second
	budget := gate
	if spec.GetStopFirst() {
		budget += gate
	}
	if build {
		budget += time.Duration(len(spec.GetParts().GetItems())) * (12*time.Minute + 2*gate)
	}
	return budget
}
