package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"

	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type startFlags struct {
	seconds *uint32
	stop    *bool
}

func bindStart(fs *flag.FlagSet) *startFlags {
	o := &startFlags{}
	fs.Func("start-seconds", "startup time in seconds (30-900, 0 = default 90)", func(s string) error {
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil || n != 0 && (n < 30 || n > 900) {
			return errors.New("expected 0 or 30-900")
		}
		v := uint32(n)
		o.seconds = &v
		return nil
	})
	bind := func(name, help string, on bool) {
		fs.BoolFunc(name, help, func(s string) error {
			v, err := strconv.ParseBool(s)
			if err != nil {
				return err
			}
			v = v == on
			if o.stop != nil && *o.stop != v {
				return errors.New("conflicting stop-first options")
			}
			o.stop = &v
			return nil
		})
	}
	bind("stop-first", "stop the old release before starting the new one", true)
	bind("no-stop-first", "keep the old release running until the new one is ready", false)
	return o
}

const startUnsupported = "the server runs an older Kadran that cannot install apps from the store; the app was saved but NOT opened. " +
	"Upgrade the server with kadran bootstrap, then run this command again"

// serverKnowsStart: sunucu cevabında iki alan HER ZAMAN doludur (K-194).
func serverKnowsStart(spec *kadranv1.AppSpec) bool {
	return spec.StartSeconds != nil && spec.StopFirst != nil
}

// ensureStart, kaydı eski sunucuda açılmış bir kurulumun düşen ayarlarını
// tamamlar. Düşen ayar ikisi birden varsayılan görünür; kullanıcının `app update`
// ile verdiği değer ezilmez.
func ensureStart(ctx context.Context, rpc kadranv1.KadranServiceClient, wanted, stored *kadranv1.AppSpec) error {
	if !serverKnowsStart(stored) {
		return errors.New(startUnsupported)
	}
	if stored.GetStartSeconds() != 0 || stored.GetStopFirst() || wanted.GetStartSeconds() == 0 && !wanted.GetStopFirst() {
		return nil
	}
	_, err := rpc.UpdateApp(ctx, &kadranv1.UpdateAppRequest{
		AppId: wanted.GetAppId(), StartSeconds: proto.Uint32(wanted.GetStartSeconds()), StopFirst: proto.Bool(wanted.GetStopFirst()),
	})
	if err != nil {
		return fmt.Errorf("could not save the start settings: %w", err)
	}
	return nil
}
