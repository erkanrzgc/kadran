// Package apprun, uygulamanın kendi imajından türeyen tek seferlik işleri
// çalıştırır: dağıtım komutları (K-201) ve dosya okuma (K-203). Çağıran,
// uygulamanın sırasını (deploy.Coordinator) tutmalıdır: işin adı sabittir.
package apprun

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/vault"
)

// Eski yan servisler aynı adı taşıyabilir. Servisler 0 ve 1'i kullanır.
const (
	commandJob = appdb.PartPrefix + "kadran-run"
	filesJob   = appdb.PartPrefix + "kadran-files"
	jobIndex   = 2
)

const (
	// CommandTimeout, bir dağıtım komutunun süre sınırı.
	CommandTimeout = 10 * time.Minute
	cleanTimeout   = 2 * time.Minute
	stopGrace      = 5 * time.Second
)

var (
	fullSHA = regexp.MustCompile("^[a-f0-9]{40}$")
	// ErrNoSource: iş imajı Kadran'ın yayınlanmış commit'inden derlenir.
	ErrNoSource = errors.New("this needs a release build of Kadran on the server")
	errNoProof  = errors.New("it ended without reporting a result")
)

// Executor, işlerin yürütücüden istediği yüzey.
type Executor interface {
	EnsureNetwork(ctx context.Context, appID string) (string, error)
	ImageBuild(ctx context.Context, req *kadranv1.ImageBuildRequest, sink execclient.BuildSink) (string, error)
	CreateReplica(ctx context.Context, opts execclient.CreateReplicaOptions) error
	StartReplica(ctx context.Context, appID, releaseID string, index uint32) error
	StopReplica(ctx context.Context, appID, releaseID string, index uint32, grace time.Duration) (uint32, error)
	RemoveReplica(ctx context.Context, appID, releaseID string, index uint32) error
	ContainerLogs(ctx context.Context, opts execclient.LogOptions, sink execclient.LogSink) error
}

// Runner, işleri çalıştırır.
type Runner struct {
	Exec   Executor
	Sealer *vault.Sealer
	// SourceCommit, çalışan kadrand'ın commit'i; boşsa hiçbir iş çalışmaz.
	SourceCommit string
	// Images, son derlenen dosya işlerinin neyden türediği ("uygulama/iş" →
	// job.from). Çağıran uygulamanın sırasını tutar.
	Images *sync.Map
}

type job struct {
	name, base string
	// from, base'in içeriğini tanıtır; boş olan iş her seferinde derlenir.
	from string
	// env düz yazıdır ve mühürlenir; sealed kayıttan gelir, zaten mühürlüdür.
	env, sealed map[string]string
	volumes     []execclient.VolumeMount
	limits      execclient.Limits
	port        uint32
	output      execclient.LogSink
}

// result, işin kanıtlı sonucu.
type result struct {
	code  int
	extra string
}

func (r Runner) run(ctx context.Context, app store.App, j job) (result, error) {
	if !fullSHA.MatchString(r.SourceCommit) {
		return result{}, ErrNoSource
	}
	// İmaj etiketini ve ağ adını da eski veya kaldırılmayı bekleyen servisten ayır.
	for name, n := j.name, 1; ; n++ {
		part := strings.TrimPrefix(j.name, appdb.PartPrefix)
		_, deployed := app.PartStates[part]
		if !deployed && !slices.ContainsFunc(app.Parts, func(p store.AppPart) bool { return p.Name == part }) {
			break
		}
		j.name = name + "-" + strconv.Itoa(n)
	}
	reused, err := r.prepare(ctx, app.ID, j)
	if err != nil {
		return result{}, err
	}
	token := newToken()
	plain := map[string]string{"KADRAN_TOKEN": token}
	maps.Copy(plain, j.env)
	env, err := r.Sealer.SealEnv(app.ID, plain)
	if err != nil {
		return result{}, err
	}
	for k, v := range j.sealed {
		// Kadran'ın kendi değişkenleri uygulamanınkilerden önce gelir.
		if _, ours := env[k]; !ours {
			env[k] = v
		}
	}
	if _, err := r.Exec.EnsureNetwork(ctx, app.ID); err != nil {
		return result{}, err
	}
	// Önceki kadrand'dan kalmış iş aynı adı tutuyor olabilir.
	if err := r.remove(ctx, app.ID, j.name); err != nil {
		return result{}, err
	}
	defer r.clean(ctx, app.ID, j.name)
	opts := execclient.CreateReplicaOptions{
		AppID: app.ID, ReleaseID: j.name, Index: jobIndex, CommitSHA: r.SourceCommit,
		Env: env, ContainerPort: j.port, Limits: j.limits, Volumes: j.volumes,
	}
	err = r.Exec.CreateReplica(ctx, opts)
	if err != nil && reused {
		// Hatırlanan imaj budanmış olabilir.
		if err := r.build(ctx, app.ID, j); err != nil {
			return result{}, err
		}
		err = r.Exec.CreateReplica(ctx, opts)
	}
	if err != nil {
		return result{}, err
	}
	if err := r.Exec.StartReplica(ctx, app.ID, j.name, jobIndex); err != nil {
		return result{}, err
	}
	return r.follow(ctx, app.ID, j, token)
}

// prepare, işin imajını derler; aynı kaynaktan derlenmişi yeniden kullanır.
// Docker önbellekteki imaj için de depoyu GitHub'dan okuyor (~4 sn).
func (r Runner) prepare(ctx context.Context, appID string, j job) (reused bool, err error) {
	if j.from == "" {
		return false, r.build(ctx, appID, j)
	}
	key := appID + "/" + j.name
	if last, ok := r.Images.Load(key); ok && last == j.from {
		return true, nil
	}
	// Etiket birazdan başka bir imajı gösterebilir.
	r.Images.Delete(key)
	if err := r.build(ctx, appID, j); err != nil {
		return false, err
	}
	r.Images.Store(key, j.from)
	return false, nil
}

func (r Runner) build(ctx context.Context, appID string, j job) error {
	image, err := r.Exec.ImageBuild(ctx, &kadranv1.ImageBuildRequest{
		Release:   &kadranv1.ReleaseRef{AppId: appID, ReleaseId: j.name},
		Source:    &kadranv1.GitSource{Host: "github.com", Owner: "erkanrzgc", Repo: "kadran", CommitSha: r.SourceCommit},
		BuildArgs: map[string]string{"BASE": j.base}, DockerfilePath: "deploy/apprun/Dockerfile",
	}, func([]byte, bool) error { return nil })
	if err != nil {
		return fmt.Errorf("could not prepare the job image: %w", err)
	}
	if image == "" {
		return errors.New("could not prepare the job image: no proof of the build")
	}
	return nil
}

// follow, işin çıktısını aktarır ve sonuç satırını bekler. Yürütücü çıkış kodunu
// bildirmiyor: sonuç satırı yoksa iş BAŞARISIZDIR.
func (r Runner) follow(ctx context.Context, appID string, j job, token string) (result, error) {
	out := &splitter{token: token, sink: j.output}
	// Satır sınırı verilmez: iş, izleme başlamadan yazmaya başlamış olabilir.
	err := r.Exec.ContainerLogs(ctx, execclient.LogOptions{AppID: appID, ReleaseID: j.name, Replica: jobIndex, Follow: true},
		func(data []byte, isStderr bool) error {
			if isStderr {
				return j.output(data, true)
			}
			return out.write(data)
		})
	if out.found != nil {
		return parseResult(*out.found)
	}
	// İptal edilen akış HATASIZ biter.
	if err := errors.Join(err, ctx.Err()); err != nil {
		return result{}, err
	}
	return result{}, errNoProof
}

func parseResult(line string) (result, error) {
	first, extra, _ := strings.Cut(line, " ")
	code, err := strconv.Atoi(first)
	if err != nil {
		return result{}, fmt.Errorf("%w: %w", errNoProof, err)
	}
	return result{code: code, extra: extra}, nil
}

func (r Runner) remove(ctx context.Context, appID, name string) error {
	if _, err := r.Exec.StopReplica(ctx, appID, name, jobIndex, stopGrace); err != nil {
		return err
	}
	return r.Exec.RemoveReplica(ctx, appID, name, jobIndex)
}

// clean, istek iptal edilmiş olsa da işi kaldırır. Hatası sonucu değiştirmez:
// kalan konteyneri aynı adlı sonraki iş kaldırır.
func (r Runner) clean(ctx context.Context, appID, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanTimeout)
	defer cancel()
	if err := r.remove(ctx, appID, name); err != nil {
		slog.Warn("could not remove the job container", "app", appID, "job", name, "error", err)
	}
}

func newToken() string {
	var b [24]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func imageTag(appID, tag string) string { return "kadran/" + appID + ":" + tag }

func limits(memory uint64, cpu, blkio uint32) execclient.Limits {
	return execclient.Limits{MemoryBytes: memory, CPUMillis: cpu, BlkioWeight: blkio}
}
