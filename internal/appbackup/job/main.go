// Tek kullanımlık yedek işi yalnız bağlanan diskler üzerinde çalışır.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type job struct {
	Name, Commit, Kind, SHA256 string
	Volumes                    []string
	SizeBytes                  uint64
	Stage                      string   `json:",omitempty"`
	Delete                     []string `json:",omitempty"`
	backup                     string
	volumes                    map[string]string
}

func main() {
	var j job
	if err := json.Unmarshal([]byte(os.Getenv("KADRAN_JOB")), &j); err != nil {
		os.Exit(1)
	}
	j.volumes = map[string]string{}
	j.backup = "/backups"
	for _, name := range j.Volumes {
		if !safe(name) || strings.Contains(name, "/") {
			os.Exit(1)
		}
		j.volumes[name] = "/disks/" + name
	}
	token := os.Getenv("KADRAN_TOKEN")
	if token == "" {
		os.Exit(1)
	}
	mode := os.Getenv("KADRAN_MODE")
	if err := j.run(mode); err != nil {
		fmt.Println(token, "error:", jobCause(err))
		os.Exit(1)
	}
	fmt.Println(token, j.SizeBytes, j.SHA256)
}

// Dosya ve bağ adları sır taşıyabilir. Sunucuya yol yerine işletim
// sisteminin hata nedenini gönder.
func jobCause(err error) string {
	var pathErr *os.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &pathErr):
		err = pathErr.Err
	case errors.As(err, &linkErr):
		err = linkErr.Err
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	return s[:min(len(s), 180)]
}

func (j *job) run(mode string) error {
	switch mode {
	case "measure":
		return j.measure()
	case "prune":
		for _, n := range j.Delete {
			if _, err := time.Parse("20060102T150405Z", n); err != nil {
				return err
			}
			for _, ext := range []string{".tar.gz", ".json"} {
				if err := os.Remove(filepath.Join(j.backup, n+ext)); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
		}
		return nil
	case "save", "load":
		if _, err := time.Parse("20060102T150405Z", j.Name); err != nil {
			return err
		}
		if mode == "save" {
			return j.save()
		}
		return j.load()
	}
	var result error
	for _, dir := range j.volumes {
		result = errors.Join(result, switchFiles(dir, j.Stage, mode))
	}
	return result
}

func (j *job) measure() error {
	for _, dir := range j.volumes {
		out, err := exec.CommandContext(context.Background(), "/kadran/busybox", "du", "-sk", dir).Output()
		if err != nil {
			return err
		}
		fields := strings.Fields(string(out))
		if len(fields) == 0 {
			return errors.New("missing disk usage")
		}
		kb, err := strconv.ParseUint(fields[0], 10, 53)
		if err != nil {
			return err
		}
		if ^uint64(0)-j.SizeBytes < kb<<10 {
			return errors.New("disk usage overflow")
		}
		j.SizeBytes += kb << 10
	}
	out, err := exec.CommandContext(context.Background(), "/kadran/busybox", "df", "-Pk", j.backup).Output() //nolint:gosec // sabit yol
	if err != nil {
		return err
	}
	fields := strings.Fields(string(out))
	if len(fields) < 6 {
		return errors.New("cannot measure disk space")
	}
	free, err := strconv.ParseUint(fields[len(fields)-3], 10, 53)
	j.SHA256 = strconv.FormatUint(free<<10, 10)
	return err
}

// Eski dizin tamamlanmadan yeni içeriğe geçilmez. İş iki taşımanın
// ortasında kesilse de ready işareti hangi kümenin eksik olduğunu söyler.
func switchFiles(dir, stage, mode string) error {
	if !strings.HasPrefix(stage, "restore-") || !safe(stage) || strings.Contains(stage, "/") {
		return errors.New("invalid stage")
	}
	work := filepath.Join(dir, stage)
	old := filepath.Join(work, "old")
	ready := filepath.Join(work, "ready")
	switch mode {
	case "swap":
		if err := os.Mkdir(old, 0700); err != nil {
			return err
		}
		if err := move(dir, old, stage); err != nil {
			return err
		}
		if err := os.Mkdir(ready, 0700); err != nil {
			return err
		}
		return move(filepath.Join(work, "new"), dir, "")
	case "undo":
		return undo(dir, stage, work, old, ready)
	case "clean":
		return os.RemoveAll(work)
	}
	return errors.New("invalid mode")
}

func undo(dir, stage, work, old, ready string) error {
	if info, err := os.Lstat(work); err != nil {
		return err
	} else if !info.IsDir() {
		return errors.New("missing working directory")
	}
	if info, err := os.Lstat(old); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	} else if !info.IsDir() {
		return errors.New("invalid previous data")
	}
	if _, err := os.Stat(ready); err == nil {
		discard := filepath.Join(work, "discard")
		if err := os.Mkdir(discard, 0700); err != nil {
			return err
		}
		if err := move(dir, discard, stage); err != nil {
			return err
		}
		if err := os.Remove(ready); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return move(old, dir, "")
}

func move(src, dst, skip string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == skip {
			continue
		}
		if err := os.Rename(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}
