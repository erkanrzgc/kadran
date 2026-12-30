package appbackup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

// jobPart, yedek işlerinin parça adıdır; "kadran-backup" ile başlayan adlar kullanıcıya kapalıdır.
const jobPart = "kadran-backup"

var fullSHA = regexp.MustCompile("^[a-f0-9]{40}$")
var baseTag = regexp.MustCompile("^kadran/[a-z][a-z0-9-]{0,31}:(part-[a-z][a-z0-9-]{0,15}-)?[a-f0-9]{40}$")
var digest = regexp.MustCompile("^[a-f0-9]{64}$")

type owner struct {
	// job, bu diskleri işleyen işin sürüm adıdır. Her sahibin kendi imaj etiketi
	// olur, imajlar uygulama durmadan önce hazırlanıp sonra yeniden kullanılır.
	base, backup, job string
	volumes           []string
}

func owners(a store.App, commit string) ([]owner, error) {
	var all []owner
	add := func(prefix, tag string, vols []store.VolumeMount) error {
		if len(vols) == 0 {
			return nil
		}
		if len(vols) >= 16 {
			return errors.New("backups need a free mount: at most 15 volumes per app or part")
		}
		o := owner{base: "kadran/" + a.ID + ":" + tag, backup: prefix + "appbackup", job: appdb.PartPrefix + jobPart}
		if len(all) > 0 {
			o.job += "-" + strconv.Itoa(len(all))
		}
		if !baseTag.MatchString(o.base) {
			return errors.New("missing or invalid live image")
		}
		for _, v := range vols {
			if appdb.ReservedVolume(prefix + v.Name) {
				return errors.New("reserved volume name")
			}
			o.volumes = append(o.volumes, prefix+v.Name)
		}
		all = append(all, o)
		return nil
	}
	if err := add("", commit, a.Volumes); err != nil {
		return nil, err
	}
	for _, p := range a.Parts {
		if a.Image != "" || strings.HasPrefix(p.Name, jobPart) {
			return nil, errors.New("invalid part for backup")
		}
		state, ok := a.PartStates[p.Name]
		if !ok {
			return nil, errors.New("deploy the app before backing up its parts")
		}
		if err := add(p.Name+"-", "part-"+p.Name+"-"+state.CommitSHA, p.Volumes); err != nil {
			return nil, err
		}
	}
	return all, nil
}

func randomID() string {
	var b [24]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Her sahibin işi kendi yerel imajından türer, böylece USER doğru kalır.
func (op *operation) build(ctx context.Context, o owner) error {
	if op.built[o.job] {
		return nil
	}
	if !fullSHA.MatchString(op.SourceCommit) || !baseTag.MatchString(o.base) {
		return errors.New("backups require a release build and a local app image")
	}
	image, err := op.Exec.ImageBuild(ctx, &v1.ImageBuildRequest{
		Release:   &v1.ReleaseRef{AppId: op.app.ID, ReleaseId: o.job},
		Source:    &v1.GitSource{Host: "github.com", Owner: "erkanrzgc", Repo: "kadran", CommitSha: op.SourceCommit},
		BuildArgs: map[string]string{"BASE": o.base}, DockerfilePath: "deploy/appbackup/Dockerfile",
	}, func([]byte, bool) error { return nil })
	if err != nil {
		return fmt.Errorf("cannot build backup image: %w", err)
	}
	if image == "" {
		return errors.New("no proof of backup image build")
	}
	if op.built == nil {
		op.built = map[string]bool{}
	}
	op.built[o.job] = true
	return nil
}

type request struct {
	Name, Commit, Kind, SHA256, Stage string
	Volumes, Delete                   []string
}

type result struct {
	size  uint64
	value string
}

func (op *operation) job(ctx context.Context, o owner, mode string) (result, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	if err := op.build(ctx, o); err != nil {
		return result{}, err
	}
	req := request{Volumes: o.volumes}
	switch mode {
	case "save":
		req.Name, req.Commit, req.Kind = op.saved.Name, op.saved.Commit, op.saved.Kind
	case "prune":
		req.Delete = op.removed
	default:
		req.Name, req.Stage, req.SHA256 = op.chosen.Name, op.stage, op.chosen.Digests[o.backup]
	}
	data, err := json.Marshal(req)
	if err != nil {
		return result{}, err
	}
	token := randomID()
	env, err := op.Sealer.SealEnv(op.app.ID, map[string]string{"KADRAN_JOB": string(data), "KADRAN_TOKEN": token, "KADRAN_MODE": mode})
	if err != nil {
		return result{}, err
	}
	if err := op.remove(ctx, o.job); err != nil {
		return result{}, err
	}
	defer func() {
		clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer stop()
		if err := op.remove(clean, o.job); err != nil {
			op.warn("remove backup job", err)
		}
	}()
	opts := execclient.CreateReplicaOptions{AppID: op.app.ID, ReleaseID: o.job, CommitSHA: op.SourceCommit,
		Env: env, ContainerPort: 8080, Volumes: mounts(o, mode),
		Limits: execclient.Limits{MemoryBytes: 256 << 20, CPUMillis: 1000, BlkioWeight: 500}}
	if err := op.Exec.CreateReplica(ctx, opts); err != nil {
		return result{}, err
	}
	if err := op.Exec.StartReplica(ctx, op.app.ID, o.job, 0); err != nil {
		return result{}, err
	}
	return op.proof(ctx, o.job, token, mode)
}

func mounts(o owner, mode string) []execclient.VolumeMount {
	out := []execclient.VolumeMount{{VolumeName: o.backup, MountPath: "/backups", ReadOnly: mode != "save" && mode != "prune"}}
	if mode != "prune" {
		for _, v := range o.volumes {
			out = append(out, execclient.VolumeMount{VolumeName: v, MountPath: "/disks/" + v, ReadOnly: mode == "save" || mode == "measure"})
		}
	}
	return out
}

func (op *operation) remove(ctx context.Context, release string) error {
	if _, err := op.Exec.StopRelease(ctx, op.app.ID, release, 5*time.Second); err != nil {
		return err
	}
	_, err := op.Exec.RemoveRelease(ctx, op.app.ID, release)
	return err
}

func (op *operation) proof(ctx context.Context, release, token, mode string) (result, error) {
	var out strings.Builder
	// Ham stderr, imajın ortamındaki sırları veya dosya adlarını içerebilir.
	// İş kendi hata nedenini de tek kullanımlık değerle stdout'a yazar.
	err := op.Exec.ContainerLogs(ctx, execclient.LogOptions{AppID: op.app.ID, ReleaseID: release, TailLines: 10, Follow: true}, func(data []byte, stderr bool) error {
		if !stderr {
			if len(data)+out.Len() > 256 {
				return errors.New("invalid backup job output")
			}
			out.Write(data)
		}
		return nil
	})
	if err != nil {
		return result{}, err
	}
	if err := ctx.Err(); err != nil {
		return result{}, err
	}
	if reason, ok := strings.CutPrefix(out.String(), token+" error: "); ok {
		return result{}, fmt.Errorf("backup job %s failed: %s", mode, strings.TrimSpace(reason))
	}
	fields := strings.Fields(out.String())
	if !strings.HasSuffix(out.String(), "\n") || len(fields) < 2 || len(fields) > 3 || fields[0] != token {
		return result{}, fmt.Errorf("backup job %s ended without proof of completion", mode)
	}
	size, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return result{}, fmt.Errorf("invalid backup job size: %w", err)
	}
	r := result{size: size}
	if len(fields) == 3 {
		r.value = fields[2]
	}
	if mode == "save" && (!digest.MatchString(r.value) || size == 0) {
		return result{}, errors.New("invalid archive digest or size")
	}
	return r, nil
}
