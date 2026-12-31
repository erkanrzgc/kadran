package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/apprun"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// maxDeployCommand, komutun bayt sınırı; göç 0023'teki CHECK ile aynı.
const maxDeployCommand = 4096

// AppJobs, uygulamanın imajıyla çalışan tek seferlik işler; apprun.Runner
// karşılıyor. Çağıran uygulamanın sırasını tutmalıdır.
type AppJobs interface {
	Command(ctx context.Context, app store.App, commit, command string, output execclient.LogSink) error
	List(ctx context.Context, app store.App, rel store.Release, part, path string) ([]apprun.File, uint32, error)
	Read(ctx context.Context, app store.App, rel store.Release, part, path string) ([]byte, string, error)
}

var errNoAppJobs = status.Error(codes.Unimplemented, "app jobs are unavailable on this server")

// deployStage, komutun dağıtımın hangi yanında çalıştığı.
type deployStage struct {
	name    string
	command func(store.App) string
	// failed, düşen komut iletisinin başı: uygulamanın durumunu söyler.
	failed string
}

var (
	preDeploy = deployStage{
		name: "pre-deploy", command: func(a store.App) string { return a.PreDeploy },
		failed: "the new release was not started because",
	}
	postDeploy = deployStage{
		name: "post-deploy", command: func(a store.App) string { return a.PostDeploy },
		failed: "the new release IS live, but",
	}
)

// CancelPostDeployOn, ctx bitince süren post-deploy komutunu keser; ilk dağıtımdan
// önce çağrılır. Komut istemcinin kopmasından etkilenmez, ama kadrand kapanırken
// onun süresini beklemek kapanışı dakikalarca uzatırdı.
func (s *Server) CancelPostDeployOn(ctx context.Context) { s.stopping = ctx }

// deployCommand, aşamanın komutunu rel'in imajıyla çalıştırır; komut yoksa bir
// şey yapmaz. Hata sürüm satırına da yazılır.
func (s *Server) deployCommand(ctx context.Context, app store.App, rel store.Release, stage deployStage, output execclient.LogSink) error {
	command := stage.command(app)
	if command == "" {
		return nil
	}
	if stage.name == postDeploy.name {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), apprun.CommandTimeout)
		defer cancel()
		if s.stopping != nil {
			stop := context.AfterFunc(s.stopping, cancel)
			defer stop()
		}
	}
	if s.jobs == nil {
		s.noteRelease(ctx, rel, "The "+stage.name+" command was skipped because app jobs are unavailable.")
		return errNoAppJobs
	}
	if err := output([]byte("\nRunning the "+stage.name+" command…\n"), false); err != nil {
		return err
	}
	err := s.jobs.Command(ctx, app, rel.CommitSHA, command, output)
	if err == nil {
		return nil
	}
	problem := "failed"
	if stage.name == postDeploy.name && s.stopping != nil && s.stopping.Err() != nil {
		problem = "did not finish because Kadran was stopping"
	}
	err = fmt.Errorf("%s its %s command %s: %w", stage.failed, stage.name, problem, err)
	s.noteRelease(ctx, rel, err.Error())
	return status.Error(codes.FailedPrecondition, err.Error())
}

// noteRelease, istek iptal edilmiş olsa da yazar (bkz. sealFailed).
func (s *Server) noteRelease(ctx context.Context, rel store.Release, detail string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sealTimeout)
	defer cancel()
	if len(detail) > maxReleaseDetail {
		detail = strings.ToValidUTF8(detail[:maxReleaseDetail], "") + "… (truncated)"
	}
	if err := s.store.NoteRelease(ctx, rel.AppID, rel.ID, detail); err != nil {
		slog.Error("could not write the release detail", "app", rel.AppID, "release", rel.ID, "error", err)
	}
}

func validateDeployCommands(spec *kadranv1.AppSpec) error {
	for _, c := range []struct{ name, value string }{
		{"pre_deploy", spec.GetPreDeploy()}, {"post_deploy", spec.GetPostDeploy()},
	} {
		if c.value == "" {
			continue
		}
		switch {
		case fromStore(spec):
			return errors.New("apps from the store cannot have deploy commands")
		case len(c.value) > maxDeployCommand:
			return fmt.Errorf("%s is longer than %d bytes", c.name, maxDeployCommand)
		case !utf8.ValidString(c.value) || strings.ContainsFunc(c.value, unicode.IsControl):
			return fmt.Errorf("%s must be one line of text", c.name)
		case strings.TrimSpace(c.value) == "":
			return fmt.Errorf("%s must not be only spaces", c.name)
		}
		// Yürütücünün sınırları işin eklediği değişkenleri de kapsar.
		env := map[string]string{"KADRAN_MODE": "run", "KADRAN_COMMAND": c.value, "KADRAN_TOKEN": strings.Repeat("0", 48)}
		for k, v := range spec.GetEnv() {
			if _, ours := env[k]; !ours {
				env[k] = v
			}
		}
		if err := validateEnv(env); err != nil {
			return fmt.Errorf("%s needs space for its job environment: %w", c.name, err)
		}
	}
	return nil
}

// fromStore, uygulamanın mağaza tarifinden kurulduğunu söyler. Değerler
// internal/catalog'daki GitOwner, GitRepo ve GitBranch'tir; o paket bütün
// tarifleri taşıdığı için kadrand'a bağlanmaz (eşitliği test sınar).
func fromStore(spec *kadranv1.AppSpec) bool {
	return strings.EqualFold(spec.GetGitOwner(), "erkanrzgc") &&
		strings.EqualFold(spec.GetGitRepo(), "kadran") && spec.GetGitBranch() == "catalog"
}

// commandState: komut sır taşıyabilir (curl başlığı gibi), denetim zinciri ise
// ekle-sadecedir. Yalnız var olduğu yazılır.
func commandState(command string) string {
	if command == "" {
		return "removed"
	}
	return "set"
}

// auditBuild, türü açık yazar; başlatma komutunda sır olabilir.
func auditBuild(params map[string]string, b *kadranv1.AppBuild) {
	if !b.GetAuto() {
		return
	}
	params["build"] = "auto"
	if b.GetKind() != "" {
		params["build"] = b.GetKind()
	}
	auditCommand(params, "build_start", b.GetStart())
}

func auditCommand(params map[string]string, name, command string) {
	if command != "" {
		params[name] = commandState(command)
	}
}
