package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	buildUnsupported = "the server runs an older Kadran that cannot build without a Dockerfile, and this setting was NOT saved. " +
		"Upgrade the server with kadran bootstrap"
	buildNeedsAuto = "-build-type and -start work only with -auto-build"
)

// buildFlags, Dockerfile'sız derlemenin seçenekleri (K-209). off yalnız
// `app update`'te vardır.
type buildFlags struct {
	auto, off   bool
	kind, start *string
}

func bindBuild(fs *flag.FlagSet) *buildFlags {
	o := &buildFlags{}
	fs.BoolVar(&o.auto, "auto-build", false, "build a github.com or gitlab.com repository that has no Dockerfile: Kadran detects the project type and writes the Dockerfile")
	fs.Func("build-type", "with -auto-build: the project type ("+strings.Join(autobuild.Kinds(), ", ")+"); empty detects it", func(s string) error {
		if s != "" && !slices.Contains(autobuild.Kinds(), s) {
			return errors.New("expected one of " + strings.Join(autobuild.Kinds(), ", "))
		}
		o.kind = &s
		return nil
	})
	fs.Func("start", "with -auto-build: the command that starts the app, e.g. 'npm run serve'; empty finds it in the repository", func(s string) error {
		o.start = &s
		return nil
	})
	return o
}

func (o *buildFlags) given() bool { return o.auto || o.off || o.kind != nil || o.start != nil }

// create, `app create`in ayarı; istenmediyse nil.
func (o *buildFlags) create(dockerfile string) (*kadranv1.AppBuild, error) {
	switch {
	case !o.given():
		return nil, nil
	case !o.auto:
		return nil, errors.New(buildNeedsAuto)
	case dockerfile != "":
		return nil, errors.New("-auto-build and -dockerfile cannot be used together")
	}
	return o.apply(&kadranv1.AppBuild{}), nil
}

func (o *buildFlags) apply(now *kadranv1.AppBuild) *kadranv1.AppBuild {
	next := proto.CloneOf(now)
	next.Auto = true
	if o.kind != nil {
		next.Kind = *o.kind
	}
	if o.start != nil {
		next.Start = *o.start
	}
	return next
}

// check, `app update`te birlikte verilemeyen seçenekler.
func (o *buildFlags) check() error {
	if o.off && (o.auto || o.kind != nil || o.start != nil) {
		return errors.New("-no-auto-build cannot be used with -auto-build, -build-type or -start")
	}
	return nil
}

// update, ayarı bugünkünün üstüne kurar: sunucu üç alanı birlikte değiştirir.
func (o *buildFlags) update(ctx context.Context, rpc kadranv1.KadranServiceClient, appID string) (*kadranv1.AppBuild, error) {
	if !o.given() {
		return nil, nil
	}
	resp, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: appID})
	if err != nil {
		return nil, err
	}
	now := resp.GetApp().GetSpec().GetBuild()
	switch {
	case now == nil:
		return nil, errors.New(buildUnsupported)
	case o.off:
		return &kadranv1.AppBuild{}, nil
	case !o.auto && !now.GetAuto():
		return nil, errors.New(buildNeedsAuto)
	}
	return o.apply(now), nil
}

// buildApplied, sunucunun ayarı gerçekten kaydettiğini denetler.
func buildApplied(asked *kadranv1.AppBuild, stored *kadranv1.AppSpec) error {
	if asked != nil && !proto.Equal(asked, stored.GetBuild()) {
		return errors.New(buildUnsupported)
	}
	return nil
}

// buildLine, ayarın tek satırlık özeti.
func buildLine(b *kadranv1.AppBuild) string {
	if !b.GetAuto() {
		return "with the repository's Dockerfile"
	}
	kind, start := "type detected on each deploy", ""
	if b.GetKind() != "" {
		kind = autobuild.Label(b.GetKind())
	}
	if b.GetStart() != "" {
		start = fmt.Sprintf(" · start: %s", b.GetStart())
	}
	return "without a Dockerfile · " + kind + start
}
