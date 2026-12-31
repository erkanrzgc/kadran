package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// maxShownStart, dağıtım çıktısına yazılan başlatma komutunun üst sınırı.
const maxShownStart = 1024

// inspectPort, yalnız tanıma için verilen port; dağıtım uygulamanınkini verir.
const inspectPort = 8080

var stagedPath = regexp.MustCompile(`^\.kadran/[0-9a-f]{16}/Dockerfile$`)

func buildFromProto(b *kadranv1.AppBuild) store.AppBuild {
	return store.AppBuild{Auto: b.GetAuto(), Kind: b.GetKind(), Start: b.GetStart()}
}

// buildToProto her zaman dolu döner: yokluğu eski sunucu demektir.
func buildToProto(b store.AppBuild) *kadranv1.AppBuild {
	return &kadranv1.AppBuild{Auto: b.Auto, Kind: b.Kind, Start: b.Start}
}

// validateBuild, Kadran'ın yazacağı Dockerfile'ın ayarlarını denetler (K-209).
func validateBuild(spec *kadranv1.AppSpec) error {
	b := spec.GetBuild()
	if !b.GetAuto() {
		if b.GetKind() != "" || b.GetStart() != "" {
			return errors.New("build: a type or start command needs automatic builds turned on")
		}
		return nil
	}
	switch {
	case spec.GetImage() != "":
		return errors.New("build: an app that runs a ready-made image is not built")
	case spec.GetDockerfilePath() != "" && spec.GetDockerfilePath() != "Dockerfile":
		return errors.New("build: give either a Dockerfile path or automatic builds, not both")
	case !githost.Supported(spec.GetGitHost()):
		return fmt.Errorf("build: automatic builds work only with repositories on %s or %s", githost.GitHub, githost.GitLab)
	}
	if err := buildOptions(buildFromProto(b), spec.GetContainerPort(), spec.GetBuildArgs()).Validate(); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return nil
}

func buildOptions(b store.AppBuild, port uint32, args map[string]string) autobuild.Options {
	return autobuild.Options{Kind: b.Kind, Start: b.Start, Port: port, BuildArgs: slices.Sorted(maps.Keys(args))}
}

// prepareBuild, otomatik derlemede Dockerfile'ı kadran-git'e hazırlatır ve
// yolunu isteğe yazar; ötekilerde isteğe dokunmaz. Ne tanındığını çıktıya yazar.
func (s *Server) prepareBuild(ctx context.Context, app store.App, req *kadranv1.ImageBuildRequest, output func([]byte, bool) error) (kind string, err error) {
	if !app.Build.Auto {
		return "", nil
	}
	git, err := s.gitAdmin()
	if err != nil {
		return "", err
	}
	plan, err := stageBuild(ctx, git, req.GetSource(), buildOptions(app.Build, app.ContainerPort, app.BuildArgs))
	if err != nil {
		return "", err
	}
	req.DockerfilePath = plan.Path
	line := "Using the repository's own Dockerfile"
	if plan.Kind != autobuild.KindDockerfile {
		line = "No Dockerfile: building as " + autobuild.Label(plan.Kind)
		switch {
		case app.Build.Start != "":
			// Kullanıcının komutu sır taşıyabilir; çıktı CI günlüğüne de gider.
			line += " · start: your own command"
		case plan.Start != "":
			line += " · start: " + plan.Start
		}
	}
	return plan.Kind, output([]byte(line+"\n\n"), false)
}

// maxHeldOutput, satır sonu beklenirken tutulan en çok çıktı. Docker'ın CMD satırı
// bundan çok kısadır: komut en çok 1024 bayt.
const maxHeldOutput = 64 << 10

var commandStep = regexp.MustCompile(`(?m)^(Step \d+/\d+ : CMD ).*`)

// hideStart, Docker'ın derleme çıktısındaki CMD adımından kullanıcının komutunu
// çıkarır. Satırın biçimine bakar, komutu aramaz: Docker onu JSON olarak kaçırıp
// yazar. Çıktı satır satır geçer; flush yarım kalan son satırı gönderir.
func hideStart(output func([]byte, bool) error) (sink func([]byte, bool) error, flush func() error) {
	var held []byte
	pass := func(n int) error {
		ready := commandStep.ReplaceAll(held[:n], []byte("${1}(your own command)"))
		held = held[n:]
		if len(ready) == 0 {
			return nil
		}
		return output(ready, false)
	}
	sink = func(data []byte, isStderr bool) error {
		if isStderr {
			return output(data, true)
		}
		held = append(held, data...)
		if len(held) > maxHeldOutput {
			return pass(len(held))
		}
		return pass(bytes.LastIndexByte(held, '\n') + 1)
	}
	return sink, func() error { return pass(len(held)) }
}

// buildImage, imajı derletir. Dockerfile'ı kullanıcının komutuyla Kadran yazdıysa
// çıktı komuttan arınır.
func (s *Server) buildImage(ctx context.Context, app store.App, req *kadranv1.ImageBuildRequest, output func([]byte, bool) error) (string, error) {
	if !app.Build.Auto || app.Build.Start == "" || req.GetDockerfilePath() == "" {
		return s.exec.ImageBuild(ctx, req, output)
	}
	sink, flush := hideStart(output)
	id, err := s.exec.ImageBuild(ctx, req, sink)
	return id, cmp.Or(err, flush())
}

// stageBuild, kadran-git'in yanıtını denetler: yol yalnız onun yazdığı dosyayı
// gösterebilir, tanınmayan depo okunur bir nedene çevrilir.
func stageBuild(ctx context.Context, git GitAdmin, src *kadranv1.GitSource, opts autobuild.Options) (autobuild.Staged, error) {
	plan, err := git.StageBuild(ctx, githost.Repo{Host: src.GetHost(), Owner: src.GetOwner(), Name: src.GetRepo()}, src.GetCommitSha(), opts)
	var p autobuild.Problem
	if errors.As(err, &p) {
		return plan, status.Error(codes.FailedPrecondition, p.Error())
	}
	if err != nil {
		return plan, err
	}
	own := plan.Kind == autobuild.KindDockerfile
	if own != (plan.Path == "") || !own && (!stagedPath.MatchString(plan.Path) || !slices.Contains(autobuild.Kinds(), plan.Kind)) || !cleanText(plan.Start, maxShownStart) {
		return autobuild.Staged{}, status.Error(codes.Internal, msgGitBadData)
	}
	return plan, nil
}

// InspectBuild, uygulama oluşturulmadan önce deponun türünü söyler.
func (s *Server) InspectBuild(ctx context.Context, req *kadranv1.InspectBuildRequest) (*kadranv1.InspectBuildResponse, error) {
	git, err := s.gitAdmin()
	if err != nil {
		return nil, err
	}
	repo := githost.Repo{Host: cmp.Or(req.GetGitHost(), githost.GitHub), Owner: req.GetGitOwner(), Name: req.GetGitRepo()}
	sha := req.GetCommitSha()
	if !repo.Valid() || (sha == "") == (req.GetGitBranch() == "") ||
		sha != "" && !github.ValidSHA(sha) || sha == "" && !github.ValidBranch(req.GetGitBranch()) {
		return nil, status.Error(codes.InvalidArgument, "give a repository and either a full commit or a branch")
	}
	if sha == "" {
		if sha, err = git.ResolveBranch(ctx, repo, "heads/"+req.GetGitBranch()); err != nil {
			return nil, err
		}
		if !github.ValidSHA(sha) {
			return nil, status.Error(codes.Internal, msgGitBadData)
		}
	}
	src := &kadranv1.GitSource{Host: repo.Host, Owner: repo.Owner, Repo: repo.Name, CommitSha: sha}
	plan, err := stageBuild(ctx, git, src, autobuild.Options{Port: inspectPort})
	if err != nil {
		return nil, err
	}
	return &kadranv1.InspectBuildResponse{Kind: plan.Kind, Start: plan.Start, GitHost: repo.Host}, nil
}
