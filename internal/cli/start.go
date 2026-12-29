package cli

import (
	"errors"
	"flag"
	"strconv"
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
