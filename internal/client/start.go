package client

import (
	"time"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// StartBudget, açılış, geri dönüş ve dağıtım komutları için ek süre verir.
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
		if spec.GetBuild().GetAuto() {
			budget += 3 * time.Minute // arşivin ayrıca indirilmesi (gitclient.stageTimeout)
		}
		budget += time.Duration(len(spec.GetParts().GetItems())) * (12*time.Minute + 2*gate)
		for _, command := range []string{spec.GetPreDeploy(), spec.GetPostDeploy()} {
			if command != "" {
				// apprun.CommandTimeout ve iptalden bağımsız temizlik süresi.
				budget += 12 * time.Minute
			}
		}
	}
	return budget
}
