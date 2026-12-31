package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

const (
	trialLabel  = "kadran-catalog-trial"
	markerFile  = ".kadran-trial"
	markerText  = "kept"
	trialDomain = "trial.example.org"
	// Arka arkaya bu kadar yanıt "açıldı" sayılır.
	wantedAnswers = 3
	startLimit    = 5 * time.Minute
	probeLimit    = 5 * time.Second
	buildLimit    = 25 * time.Minute
	dockerLimit   = 2 * time.Minute
	logTail       = 1500
)

// limits, yürütücünün konteynere koyduğu sınırlar (internal/dockerdrv/container.go).
var limits = []string{"--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--pids-limit", "512", "--log-opt", "max-size=10m", "--cpus", "2"}

// Result, tek tarifin denemesi. Note, denemenin neden düştüğüdür.
type Result struct {
	Update
	OK      bool   `json:"ok"`
	Note    string `json:"note,omitempty"`
	Seconds int    `json:"seconds"`
}

// trial, tek tarifi kurar: eski imajla açılır, veri yazılır, aynı diskle yeni
// imaja geçilir, konteynerler silinip bir kez daha kurulur. Kullanıcının
// yükseltmesi de bu yoldan geçer.
type trial struct {
	app      catalog.App
	name     string // docker adlarının ön eki ve ağın adı
	dir      string // derleme dosyaları ve diskler
	settings catalog.Settings
	password string
}

func try(ctx context.Context, root string, update Update) Result {
	begin := time.Now()
	result := Result{Update: update}
	if err := runTrial(ctx, root, update); err != nil {
		result.Note = err.Error()
	} else {
		result.OK = true
	}
	result.Seconds = int(time.Since(begin).Seconds())
	return result
}

func runTrial(ctx context.Context, root string, update Update) (err error) {
	app, settings, err := lookup(update.ID)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", trialLabel+"-*")
	if err != nil {
		return err
	}
	t := &trial{
		app: app, dir: dir, settings: settings, password: randomHex(),
		name: "kadran-trial-" + strings.ReplaceAll(update.ID, "/", "-"),
	}
	defer func() { err = errors.Join(err, t.clean(app, update)) }()
	if err := t.prepare(ctx, root); err != nil {
		return err
	}
	rounds := []string{"new", "again"}
	if update.gone() {
		// Eski imaj indirilemiyor: ilk açılış ve veri yeni imajla olur.
		if err := t.start(ctx, with(app, update.Changes), "new"); err != nil {
			return fmt.Errorf("the new version does not open: %w", err)
		}
		rounds = rounds[1:]
	} else if err := t.start(ctx, app, "old"); err != nil {
		return fmt.Errorf("today's version does not open here, so the new one was not tried: %w", err)
	}
	before, err := t.write(ctx)
	if err != nil {
		return err
	}
	for _, round := range rounds {
		t.stop(ctx)
		if err := t.start(ctx, with(app, update.Changes), round); err != nil {
			return fmt.Errorf("%s: %w", map[string]string{"new": "the new version does not open with the data of the old one", "again": "the new version does not open a second time"}[round], err)
		}
		if err := t.compare(ctx, before); err != nil {
			return err
		}
	}
	return nil
}

// lookup, tarifi ve denemede kullanılacak ortam değişkenlerini verir.
func lookup(id string) (catalog.App, catalog.Settings, error) {
	if name, ok := strings.CutPrefix(id, "services/"); ok {
		s, found := catalog.FindService(name)
		if !found {
			return catalog.App{}, catalog.Settings{}, fmt.Errorf("no service named %s", name)
		}
		env := catalog.App{Secrets: s.Secrets, Parts: []catalog.Part{s.Part}}.Settings(trialDomain, nil).Parts[0]
		return s.Recipe(), catalog.Settings{App: env}, nil
	}
	app, found := catalog.Find(id)
	if !found {
		return catalog.App{}, catalog.Settings{}, fmt.Errorf("no app named %s", id)
	}
	return app, app.Settings(trialDomain, nil), nil
}

func (t *trial) prepare(ctx context.Context, root string) error {
	if err := docker(ctx, dockerLimit, "network", "create", "--label", trialLabel, t.name); err != nil {
		return err
	}
	if slices.Contains(t.app.Needs, catalog.Postgres) {
		if err := t.serve(ctx, root, "postgres", "db", "/var/lib/postgresql"); err != nil {
			return err
		}
		t.settings.App["DATABASE_URL"] = "postgresql://app:" + t.password + "@db:5432/app"
	}
	if slices.Contains(t.app.Needs, catalog.Redis) {
		if err := t.serve(ctx, root, "redis", "redis", "/data"); err != nil {
			return err
		}
		t.settings.App["REDIS_URL"] = "redis://:" + t.password + "@redis:6379/0"
	}
	return nil
}

// serve, Kadran'ın kendi Postgres ya da Redis imajını açar.
func (t *trial) serve(ctx context.Context, root, kind, alias, data string) error {
	files := filepath.Join(t.dir, kind)
	if err := os.CopyFS(filepath.Join(files, "deploy", kind), os.DirFS(filepath.Join(root, "deploy", kind))); err != nil {
		return err
	}
	tag := trialLabel + ":" + kind
	if err := docker(ctx, buildLimit, "build", "-q", "-t", tag, "-f", filepath.Join(files, "deploy", kind, "Dockerfile"), files); err != nil {
		return err
	}
	name := t.name + "-" + alias
	args := t.runArgs(name, alias, 512, []string{"--mount", "type=volume,dst=" + data}, map[string]string{
		"KADRAN_DB_MODE": "server", "KADRAN_DB_ADMIN_PASSWORD": randomHex(), "KADRAN_DB_APP_PASSWORD": t.password,
	})
	if err := docker(ctx, dockerLimit, append(args, tag)...); err != nil {
		return err
	}
	port := map[string]uint32{"postgres": 5432, "redis": 6379}[kind]
	return t.wait(ctx, name, port, "", startLimit)
}

func (t *trial) runArgs(name, alias string, memory uint64, mounts []string, env map[string]string) []string {
	args := slices.Concat([]string{"run", "-d", "--label", trialLabel + "=" + t.name, "--name", name, "--network", t.name, "--network-alias", alias,
		"--memory", strconv.FormatUint(memory, 10) + "m"}, limits, mounts)
	for key, value := range env {
		args = append(args, "-e", key+"="+value)
	}
	return args
}

// container, birlikte açılan imajlardan biri.
type container struct {
	name, alias, dockerfile string
	user                    int
	port                    uint32
	health                  string
	memory                  uint64
	volumes                 []catalog.Volume
	env                     map[string]string
}

func (t *trial) containers(app catalog.App) []container {
	var out []container
	for i, p := range app.Parts {
		out = append(out, container{name: p.Name, alias: p.Name, dockerfile: app.PartDockerfile(p), user: p.User, port: p.Port,
			memory: p.Memory, volumes: p.Volumes, env: t.settings.Parts[i]})
	}
	return append(out, container{name: "app", alias: "app", dockerfile: app.DockerfilePath(), user: app.User, port: app.Port,
		health: app.Health, memory: app.Memory, volumes: app.Volumes, env: t.settings.App})
}

func (t *trial) disk(container, volume string) string {
	return filepath.Join(t.dir, "disks", container, volume)
}

func (t *trial) start(ctx context.Context, app catalog.App, round string) error {
	files := filepath.Join(t.dir, round)
	for name, body := range app.Files() {
		path := filepath.Join(files, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // konteyner bu dosyaları okur
			return err
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil { //nolint:gosec // konteyner bu dosyaları okur
			return err
		}
	}
	for _, c := range t.containers(app) {
		tag := t.name + ":" + c.name + "-" + round
		if err := docker(ctx, buildLimit, "build", "-q", "-t", tag, "-f", filepath.Join(files, filepath.FromSlash(c.dockerfile)), files); err != nil {
			return err
		}
		var mounts []string
		for _, v := range c.volumes {
			dir := t.disk(c.name, v.Name)
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return err
			}
			if err := os.Chown(dir, c.user, c.user); err != nil {
				return err
			}
			mounts = append(mounts, "-v", dir+":"+v.Path)
		}
		name := t.name + "-" + c.name
		if err := docker(ctx, dockerLimit, append(t.runArgs(name, c.alias, c.memory, mounts, c.env), tag)...); err != nil {
			return err
		}
		limit := max(startLimit, time.Duration(app.StartSeconds)*time.Second)
		if err := t.wait(ctx, name, c.port, c.health, limit); err != nil {
			return err
		}
	}
	return nil
}

// stop, uygulamayı ve parçalarını siler; diskler ve Postgres ile Redis kalır.
func (t *trial) stop(ctx context.Context) {
	for _, c := range slices.Backward(t.containers(t.app)) {
		_ = docker(ctx, dockerLimit, "stop", "-t", "30", t.name+"-"+c.name)
		_ = docker(ctx, dockerLimit, "rm", "-f", "-v", t.name+"-"+c.name)
	}
}

// wait, konteyner arka arkaya yanıt verene kadar bekler. Sağlık yolu yoksa
// (servisler) portun açılması yeter.
func (t *trial) wait(ctx context.Context, name string, port uint32, health string, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	last := errors.New("no answer yet")
	for good := 0; good < wantedAnswers; {
		state, err := output(ctx, "inspect", "-f", "{{.State.Running}} {{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name)
		if ctx.Err() != nil {
			return fmt.Errorf("%s did not open in %s (%w)\n%s", name, limit, last, tail(name))
		}
		if err != nil {
			return err
		}
		running, ip, _ := strings.Cut(strings.TrimSpace(state), " ")
		if running != "true" {
			return fmt.Errorf("%s stopped\n%s", name, tail(name))
		}
		if health == "" {
			last = knock(ctx, ip, port)
		} else {
			last = probe(ctx, ip, port, health)
		}
		if last == nil {
			good++
		} else {
			good = 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return nil
}

// probe, kadrand'ın sağlık ölçütü (internal/deploy/probe.go): 400'ün altındaki
// yanıt sağlıklıdır, yönlendirme izlenmez.
func probe(ctx context.Context, ip string, port uint32, health string) error {
	address := "http://" + net.JoinHostPort(ip, strconv.FormatUint(uint64(port), 10)) + health
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: probeLimit, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req) //nolint:gosec // denemenin kendi konteyneri
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("%s answered %d", health, resp.StatusCode)
	}
	return nil
}

func knock(ctx context.Context, ip string, port uint32) error {
	dialer := net.Dialer{Timeout: probeLimit}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.FormatUint(uint64(port), 10)))
	if err != nil {
		return err
	}
	return conn.Close()
}

// written, sürüm değişince yerinde durması gereken veri.
type written struct {
	marks  []string       // işaret konan diskler
	files  map[string]int // diskteki dosya sayısı
	tables int            // uygulamanın Postgres tabloları
}

const (
	countTables = "SELECT count(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog', 'information_schema', 'kadran_trial')"
	writeRow    = "CREATE SCHEMA kadran_trial; CREATE TABLE kadran_trial.mark AS SELECT 'kept' AS word"
	readRow     = "SELECT word FROM kadran_trial.mark"
)

// write, her diske bir dosya ve Postgres'e bir satır koyar.
func (t *trial) write(ctx context.Context) (written, error) {
	w := written{files: map[string]int{}}
	for _, c := range t.containers(t.app) {
		for _, v := range c.volumes {
			dir := t.disk(c.name, v.Name)
			count, err := countFiles(dir)
			if err != nil {
				return w, err
			}
			w.files[dir] = count
			if err := putMark(dir, c.user); err != nil {
				return w, err
			}
			w.marks = append(w.marks, dir)
		}
	}
	if !slices.Contains(t.app.Needs, catalog.Postgres) {
		return w, nil
	}
	var err error
	if w.tables, err = t.tables(ctx); err != nil {
		return w, err
	}
	_, err = t.sql(ctx, writeRow)
	return w, err
}

// putMark, diske işaret dosyasını koyar. Diske yabancı bir konteyner de yazıyor
// ve bu program root: hazır bir bağlantı izlenmez (O_EXCL), diskin dışına çıkılmaz.
func putMark(dir string, user int) error {
	disk, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = disk.Close() }()
	file, err := disk.OpenFile(markerFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(markerText)
	if user != 0 {
		err = errors.Join(err, file.Chown(user, user))
	}
	return errors.Join(err, file.Close())
}

// hasMark, işaret aynen duruyorsa true; yerine konmuş bağlantı sayılmaz.
func hasMark(dir string) bool {
	disk, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer func() { _ = disk.Close() }()
	info, err := disk.Lstat(markerFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(markerText)) {
		return false
	}
	body, err := disk.ReadFile(markerFile)
	return err == nil && string(body) == markerText
}

func (t *trial) compare(ctx context.Context, before written) error {
	for _, dir := range before.marks {
		if !hasMark(dir) {
			return fmt.Errorf("the data written before is gone: %s", filepath.Base(dir))
		}
	}
	for dir, was := range before.files {
		if now, err := countFiles(dir); err != nil || (was > 0 && now <= 1) {
			return fmt.Errorf("the files of the old version are gone: %s", filepath.Base(dir))
		}
	}
	if !slices.Contains(t.app.Needs, catalog.Postgres) {
		return nil
	}
	word, err := t.sql(ctx, readRow)
	if err != nil {
		return err
	}
	tables, err := t.tables(ctx)
	if err != nil {
		return err
	}
	if word != "kept" || (before.tables > 0 && tables == 0) {
		return errors.New("the database lost the data written before")
	}
	return nil
}

func (t *trial) tables(ctx context.Context) (int, error) {
	answer, err := t.sql(ctx, countTables)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(answer)
}

func (t *trial) sql(ctx context.Context, query string) (string, error) {
	out, err := output(ctx, "exec", "-e", "PGPASSWORD="+t.password, t.name+"-db", "psql", "-X", "-Atq", "-v", "ON_ERROR_STOP=1", "-h", "127.0.0.1", "-U", "app", "-d", "app", "-c", query)
	return strings.TrimSpace(out), err
}

func countFiles(dir string) (int, error) {
	count := 0
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			count++
		}
		// Çalışan uygulama dosya silebilir; kaybolan dosya sayılmaz.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
	return count, err
}

// clean, denemenin açtığı her şeyi kaldırır. Önceden duran imajlara dokunmaz:
// indirilen taban imajlar silinmezse koşucunun diski dolar, ama başka bir
// konteynerin kullandığını docker zaten silmez.
func (t *trial) clean(app catalog.App, update Update) error {
	ctx, cancel := context.WithTimeout(context.Background(), dockerLimit)
	defer cancel()
	ids, err := output(ctx, "ps", "-aq", "--filter", "label="+trialLabel+"="+t.name)
	if err != nil {
		return err
	}
	if names := strings.Fields(ids); len(names) > 0 {
		err = docker(ctx, dockerLimit, append([]string{"rm", "-f", "-v"}, names...)...)
	}
	err = errors.Join(err, docker(ctx, dockerLimit, "network", "rm", t.name), os.RemoveAll(t.dir))
	for _, round := range []string{"old", "new", "again"} {
		for _, c := range t.containers(app) {
			_ = docker(ctx, dockerLimit, "rmi", t.name+":"+c.name+"-"+round)
		}
	}
	for _, c := range update.Changes {
		repository := c.Image[:strings.LastIndex(c.Image, ":")]
		_ = docker(ctx, dockerLimit, "rmi", repository+"@"+c.Old, repository+"@"+c.Pin.Digest)
	}
	return err
}

func randomHex() string {
	raw := make([]byte, 16)
	_, _ = rand.Read(raw) // Hata döndürmez.
	return hex.EncodeToString(raw)
}

func docker(ctx context.Context, limit time.Duration, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	_, err := output(ctx, args...)
	return err
}

func output(ctx context.Context, args ...string) (string, error) {
	var out, problem bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // sabit program, tarifin değerleri
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w\n%s", args[0], err, ending(problem.String()))
	}
	return out.String(), nil
}

// tail, düşen konteynerin son satırları.
func tail(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), dockerLimit)
	defer cancel()
	raw, _ := exec.CommandContext(ctx, "docker", "logs", "--tail", "25", name).CombinedOutput() //nolint:gosec // denemenin kendi konteyneri
	return ending(string(raw))
}

func ending(text string) string {
	text = strings.ToValidUTF8(strings.TrimSpace(text), "")
	if len(text) > logTail {
		text = strings.ToValidUTF8(text[len(text)-logTail:], "")
	}
	return text
}
