package apprun

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/execclient"
	"github.com/erkanrzgc/kadran/internal/store"
)

const (
	// MaxFiles, listede gösterilen en çok ad.
	MaxFiles = 1000
	// MaxFileBytes, indirilebilen en büyük dosya. Konteyner günlüğü 3 × 10 MiB'ta
	// döner; dosya base64 olarak oradan geçiyor.
	MaxFileBytes = 5 << 20
	// maxJobOutput, işin yazabileceği en çok bayt (base64 5 MiB ≈ 7 MiB).
	maxJobOutput = 8 << 20
	filesTimeout = 5 * time.Minute
	filesMemory  = 128 << 20
	filesCPU     = 1000
	filesBlkio   = 100
	maxPath      = 1024
)

// fileErrors, deploy/apprun/run.sh'in çıkış kodları.
var fileErrors = map[int]error{
	3: status.Error(codes.NotFound, "there is no such path, or the app's own user cannot reach it"),
	4: status.Error(codes.FailedPrecondition, "only ordinary files and folders can be read"),
	5: status.Error(codes.FailedPrecondition, "this is a file, not a folder — download it with -get"),
	6: status.Error(codes.PermissionDenied, "the app's own user is not allowed to read this"),
	7: status.Error(codes.FailedPrecondition, "this is a folder, not a file"),
	8: status.Error(codes.Aborted, "the folder changed while it was being read — try again"),
	9: status.Errorf(codes.FailedPrecondition, "the file is larger than %d MB", MaxFileBytes>>20),
}

// File, listedeki bir addır. Kind: "file", "dir", "link" ya da "other".
type File struct {
	Name, Kind string
	Size       uint64
	Modified   int64
}

// CheckPath, yolun mutlak olduğunu ve yukarı çıkmadığını denetler.
func CheckPath(path string) error {
	switch {
	case !strings.HasPrefix(path, "/"):
		return errors.New("the path must start with /")
	case len(path) > maxPath:
		return fmt.Errorf("the path is longer than %d bytes", maxPath)
	case strings.ContainsRune(path, 0):
		return errors.New("the path must not contain a NUL byte")
	case slices.Contains(strings.Split(path, "/"), ".."):
		return errors.New(`the path must not contain ".."`)
	}
	return nil
}

// List, dizindeki adları döndürür; hidden, sınırı aştığı için gösterilmeyenler.
func (r Runner) List(ctx context.Context, app store.App, rel store.Release, part, path string) (files []File, hidden uint32, err error) {
	out, extra, err := r.files(ctx, app, rel, part, "list", path, MaxFiles)
	if err != nil {
		return nil, 0, err
	}
	more, err := strconv.ParseUint(extra, 10, 32)
	if err != nil {
		return nil, 0, fmt.Errorf("could not read the file list: %w", err)
	}
	files, err = parseList(out)
	return files, uint32(more), err
}

// Read, dosyanın içeriğini ve SHA-256'sını döndürür.
func (r Runner) Read(ctx context.Context, app store.App, rel store.Release, part, path string) (data []byte, sum string, err error) {
	out, sum, err := r.files(ctx, app, rel, part, "read", path, MaxFileBytes)
	if err != nil {
		return nil, "", err
	}
	if data, err = decode(out); err != nil {
		return nil, "", fmt.Errorf("could not read the file: %w", err)
	}
	if len(data) > MaxFileBytes {
		return nil, "", fileErrors[9]
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
		return nil, "", errors.New("the file did not arrive whole — try again")
	}
	return data, sum, nil
}

func (r Runner) files(ctx context.Context, app store.App, rel store.Release, part, mode, path string, limit int) (out []byte, extra string, err error) {
	if err := CheckPath(path); err != nil {
		return nil, "", status.Error(codes.InvalidArgument, err.Error())
	}
	j, err := filesJobFor(app, rel, part)
	if err != nil {
		return nil, "", err
	}
	j.env = map[string]string{"KADRAN_MODE": mode, "KADRAN_PATH": path, "KADRAN_LIMIT": strconv.Itoa(limit)}
	j.output = func(data []byte, isStderr bool) error {
		if isStderr {
			return nil
		}
		if len(out)+len(data) > maxJobOutput {
			return errors.New("the job wrote too much")
		}
		out = append(out, data...)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, filesTimeout)
	defer cancel()
	res, err := r.run(ctx, app, j)
	if err != nil {
		return nil, "", fmt.Errorf("could not look into the app: %w", err)
	}
	if res.code == 0 {
		return out, res.extra, nil
	}
	if err, known := fileErrors[res.code]; known {
		return nil, "", err
	}
	return nil, "", fmt.Errorf("could not look into the app: the job exited with code %d", res.code)
}

// filesJobFor, uygulamanın ya da yan servisin disklerini kendi yerlerine SALT
// OKUNUR bağlayan işi kurar. Uygulamanın ortamı işe verilmez.
func filesJobFor(app store.App, rel store.Release, part string) (job, error) {
	j := job{name: filesJob, port: app.ContainerPort, limits: limits(filesMemory, filesCPU, filesBlkio)}
	volumes, prefix := app.Volumes, ""
	if part == "" {
		j.base = imageTag(app.ID, rel.CommitSHA)
		j.from = j.base + "@" + rel.ImageID
	} else {
		i := slices.IndexFunc(app.Parts, func(p store.AppPart) bool { return p.Name == part })
		if i < 0 {
			return job{}, status.Errorf(codes.NotFound, "%s has no side service named %q", app.ID, part)
		}
		state, ok := app.PartStates[part]
		if !ok {
			return job{}, status.Errorf(codes.FailedPrecondition, "%s has not been deployed with %s yet", app.ID, part)
		}
		j.base = imageTag(app.ID, appdb.PartPrefix+part+"-"+state.CommitSHA)
		j.from = j.base + "@" + state.Hash
		volumes, prefix = app.Parts[i].Volumes, part+"-"
	}
	for _, v := range volumes {
		j.volumes = append(j.volumes, execclient.VolumeMount{VolumeName: prefix + v.Name, MountPath: v.MountPath, ReadOnly: true})
	}
	return j, nil
}

func decode(out []byte) ([]byte, error) {
	return base64.StdEncoding.DecodeString(string(bytes.ReplaceAll(out, []byte("\n"), nil)))
}

func parseList(out []byte) ([]File, error) {
	stats, encoded, found := strings.Cut(string(out), "\n\n")
	if !found || strings.TrimSpace(stats) == "" {
		return nil, nil
	}
	raw, err := decode([]byte(encoded))
	if err != nil {
		return nil, fmt.Errorf("could not read the file names: %w", err)
	}
	names := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	lines := strings.Split(strings.TrimSpace(stats), "\n")
	if len(names) != len(lines) {
		return nil, fileErrors[8]
	}
	files := make([]File, 0, len(lines))
	for i, line := range lines {
		file, err := parseStat(line)
		if err != nil {
			return nil, err
		}
		file.Name = names[i]
		files = append(files, file)
	}
	slices.SortFunc(files, func(a, b File) int { return cmp.Compare(a.Name, b.Name) })
	return files, nil
}

// parseStat, "<onaltılık kip> <boyut> <zaman>" satırını okur.
func parseStat(line string) (File, error) {
	f := strings.Fields(line)
	if len(f) != 3 {
		return File{}, fmt.Errorf("could not read the file list: unexpected line %q", line)
	}
	mode, modeErr := strconv.ParseUint(f[0], 16, 32)
	size, sizeErr := strconv.ParseUint(f[1], 10, 64)
	modified, timeErr := strconv.ParseInt(f[2], 10, 64)
	if err := errors.Join(modeErr, sizeErr, timeErr); err != nil {
		return File{}, fmt.Errorf("could not read the file list: %w", err)
	}
	kind := "other"
	switch mode & 0xF000 {
	case 0x8000:
		kind = "file"
	case 0x4000:
		kind = "dir"
	case 0xA000:
		kind = "link"
	}
	return File{Kind: kind, Size: size, Modified: modified}, nil
}
