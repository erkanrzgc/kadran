package cli

import (
	"errors"
	"fmt"
	"strconv"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
)

func rateLimit(raw string) (uint32, error) {
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || !proxydrv.ValidRequestLimit(uint32(n)) {
		return 0, fmt.Errorf("use a whole number from %d to %d, or 0", proxydrv.MinRequestLimit, proxydrv.MaxRequestLimit)
	}
	return uint32(n), nil
}

// limitApplied: eski sunucu tanımadığı alanı sessizce atar.
func limitApplied(req *kadranv1.UpdateAppRequest, s *kadranv1.AppSpec) error {
	if req.RequestLimit != nil && req.GetRequestLimit() != s.GetRequestLimit() {
		return errors.New("the server did not save the request limit. Upgrade the server and try again")
	}
	return nil
}

func limitLine(n uint32) string {
	if n == 0 {
		return "off"
	}
	return fmt.Sprintf("%d requests a minute from one visitor", n)
}
