package cli

import (
	"errors"
	"fmt"
	"time"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func sleepMinutes(raw string) (uint32, error) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid sleep duration: %w", err)
	}
	if d == 0 {
		return 0, nil
	}
	if d < 5*time.Minute || d > 168*time.Hour || d%time.Minute != 0 {
		return 0, errors.New("use whole minutes from 5m to 168h, or 0")
	}
	return uint32(d / time.Minute), nil
}

func sleepApplied(req *kadranv1.UpdateAppRequest, s *kadranv1.AppSpec) error {
	if req.SleepAfterMinutes != nil && (s == nil || req.GetSleepAfterMinutes() != s.GetSleepAfterMinutes()) {
		return errors.New("the server did not return the requested sleep setting. Upgrade the server and try again")
	}
	return nil
}
