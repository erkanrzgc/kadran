package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path"
	"strings"

	"github.com/erkanrzgc/kadran/internal/gitref"
	"github.com/erkanrzgc/kadran/internal/imageapp"
	"github.com/erkanrzgc/kadran/internal/imageref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/registry"
)

func (c *cli) images() *registry.Client {
	if c.registry != nil {
		return c.registry
	}
	return registry.New()
}

// checkImageFlags, -image ile depo bayraklarının karıştırılmasını önler.
func checkImageFlags(fs *flag.FlagSet, image string) error {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if image == "" {
		if set["user"] {
			return errors.New("-user is only for ready-made images: use it with -image")
		}
		return nil
	}
	for _, name := range []string{"repo", "branch", "dockerfile", "build-arg", "auto-build", "build-type", "start", "parts"} {
		if set[name] {
			return fmt.Errorf("-image and -%s cannot be used together: a ready-made image is not built from a repository", name)
		}
	}
	return nil
}

// warnUnkept, imajın kalıcı saydığı ama diske bağlanmamış yolları söyler.
func (c *cli) warnUnkept(img registry.Image, volumes []*kadranv1.AppVolume) {
	for _, p := range imageapp.Unkept(img, volumes) {
		fmt.Fprintf(c.stderr, "%s: warning: the image keeps data in %s, and it is lost on every deploy without a persistent disk: -volume %s:%s\n",
			progName, p, volumeNameFor(p), p)
	}
}

func volumeNameFor(p string) string {
	name := strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(path.Base(p))), "-0123456789")
	if name == "" {
		return "data"
	}
	return name
}

// deployRequest, neyin dağıtılacağını çözer: commit ya da imaj özeti. label
// yalnız imajda doludur.
func (c *cli) deployRequest(ctx context.Context, rpc kadranv1.KadranServiceClient, appID string, o *deployOpts) (req *kadranv1.DeployRequest, label string, err error) {
	if d := *o.digest; d != "" {
		if *o.commit != "" || *o.branch != "" {
			return nil, "", errors.New("-digest cannot be used with -commit or -branch")
		}
		if !imageref.ValidDigest(d) {
			return nil, "", fmt.Errorf("-digest must be sha256: and 64 hex digits (%q)", d)
		}
		return &kadranv1.DeployRequest{AppId: appID, ImageDigest: d}, "image " + shortImage(d), nil
	}
	sha, err := c.resolveCommit(ctx, rpc, appID, *o.commit, *o.branch)
	var image *gitref.ImageAppError
	if !errors.As(err, &image) {
		return &kadranv1.DeployRequest{AppId: appID, CommitSha: sha}, "", err
	}
	spec := image.Spec
	if *o.branch != "" {
		return nil, "", errors.New("this app runs a ready-made image, so it has no branch — change the image with: kadran app update -image")
	}
	img, err := imageapp.Resolve(ctx, c.images(), rpc, spec)
	if err != nil {
		return nil, "", err
	}
	c.warnUnkept(img, spec.GetVolumes())
	return &kadranv1.DeployRequest{AppId: appID, ImageDigest: img.Digest}, spec.GetImage() + " (" + shortImage(img.Digest) + ")", nil
}

// sourceOf, uygulamanın neyden kurulduğu; branch imajda "-" olur.
func sourceOf(s *kadranv1.AppSpec) (source, branch string) {
	if s.GetImage() != "" {
		return s.GetImage(), "-"
	}
	return s.GetGitHost() + "/" + s.GetGitOwner() + "/" + s.GetGitRepo(), s.GetGitBranch()
}

// sourceLine, "Source" satırının metni.
func sourceLine(s *kadranv1.AppSpec) string {
	source, branch := sourceOf(s)
	switch {
	case s.GetImage() == "":
		return source + " (" + branch + ")"
	case s.GetImageUser() != "":
		return source + " (ready-made image, user " + s.GetImageUser() + ")"
	}
	return source + " (ready-made image)"
}

// releaseSource, sürüm tablosundaki kısa kimlik: commit ya da imajın özeti.
func releaseSource(r *kadranv1.Release) string {
	if _, digest, ok := strings.Cut(r.GetImage(), "@"); ok {
		return shortImage(digest)
	}
	return shortSHA(r.GetCommitSha())
}
