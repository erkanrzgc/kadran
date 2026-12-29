package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func publish(dst string, write func(io.Writer) error) error {
	return publishAfter(dst, write, nil)
}

func publishAfter(dst string, write func(io.Writer) error, ready func(int64) error) error {
	tmp := dst + ".partial"
	if _, err := os.Lstat(dst); err == nil {
		return errors.New("backup already exists")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	err = write(f)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if ready != nil {
		info, err := os.Stat(tmp)
		if err != nil {
			return err
		}
		if err := ready(info.Size()); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}

func (j *job) save() error {
	// Aynı anda tek iş çalışır: duran her yarım dosya kesilmiş bir işin artığıdır.
	partial, err := filepath.Glob(filepath.Join(j.backup, "*.partial"))
	if err != nil {
		return err
	}
	for _, file := range partial {
		if err := os.Remove(file); err != nil {
			return err
		}
	}
	base := filepath.Join(j.backup, j.Name)
	sum := sha256.New()
	// Arşivin asıl adı, özet ve boyut da diske yazıldıktan sonra görünür.
	return publishAfter(base+".tar.gz", func(w io.Writer) error {
		// Uygulama bu sırada duruyor: küçük arşiv yerine kısa kesinti.
		z, err := gzip.NewWriterLevel(io.MultiWriter(w, sum), gzip.BestSpeed)
		if err != nil {
			return err
		}
		tw := tar.NewWriter(z)
		for name, dir := range j.volumes {
			if err := pack(tw, name, dir); err != nil {
				return err
			}
		}
		return errors.Join(tw.Close(), z.Close())
	}, func(size int64) error {
		j.SizeBytes = uint64(size)
		j.SHA256 = hex.EncodeToString(sum.Sum(nil))
		return publish(base+".json", func(w io.Writer) error { return json.NewEncoder(w).Encode(j) })
	})
}

func pack(tw *tar.Writer, name, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || file == dir {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		// Yuva ve boru veri taşımaz, uygulama açılırken yeniden kurar.
		if info.Mode()&(os.ModeSocket|os.ModeNamedPipe) != 0 {
			return nil
		}
		// Bağın hedefi olduğu gibi saklanır: MySQL mutlak, npm "../" bağlar kurar.
		// Açarken os.Root bağın üzerinden disk dışına yazdırmaz.
		var link string
		if info.Mode()&os.ModeSymlink != 0 {
			if link, err = os.Readlink(file); err != nil {
				return err
			}
		} else if !info.IsDir() && !info.Mode().IsRegular() {
			return errors.New("unsupported file type")
		}
		h, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		h.Name = path.Join(name, filepath.ToSlash(rel))
		if !safe(filepath.ToSlash(rel)) {
			return errors.New("invalid archive path")
		}
		if err = tw.WriteHeader(h); err != nil || !info.Mode().IsRegular() {
			return err
		}
		f, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

// Linux dosya adında ters eğik çizgi, iki nokta ve bozuk UTF-8 geçerlidir.
func safe(name string) bool {
	return filepath.IsLocal(filepath.FromSlash(name)) && name == path.Clean(name) && name != "."
}

func extract(r io.Reader, dirs map[string]string) error {
	tr := tar.NewReader(r)
	roots := map[string]*os.Root{}
	for name, dir := range dirs {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		roots[name] = root
	}
	var finish []func() error
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		volume, name, ok := strings.Cut(strings.TrimSuffix(h.Name, "/"), "/")
		root := roots[volume]
		if !ok || !safe(volume) || !safe(name) || root == nil {
			return errors.New("invalid archive path")
		}
		if err := unpack(root, name, h, tr); err != nil {
			return err
		}
		if h.Typeflag == tar.TypeDir {
			finish = append(finish, func() error { return root.Chmod(name, h.FileInfo().Mode().Perm()) })
		}
	}
	for i := len(finish) - 1; i >= 0; i-- {
		if err := finish[i](); err != nil {
			return err
		}
	}
	return nil
}

func unpack(root *os.Root, name string, h *tar.Header, r io.Reader) error {
	switch h.Typeflag {
	case tar.TypeDir:
		return root.Mkdir(name, 0700)
	case tar.TypeSymlink:
		return root.Symlink(h.Linkname, name)
	case tar.TypeReg:
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, r)
		return errors.Join(err, f.Chmod(h.FileInfo().Mode().Perm()), f.Close(), root.Chtimes(name, h.ModTime, h.ModTime))
	default:
		return errors.New("unsupported entry")
	}
}

func (j *job) load() error {
	file, err := os.Open(filepath.Join(j.backup, j.Name+".tar.gz"))
	if err != nil {
		return err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err = io.Copy(sum, file); err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != j.SHA256 {
		return errors.New("backup checksum mismatch")
	}
	if _, err = file.Seek(0, 0); err != nil {
		return err
	}
	z, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	dirs := map[string]string{}
	for name, dir := range j.volumes {
		stage := filepath.Join(dir, j.Stage)
		if err := os.Mkdir(stage, 0700); err != nil {
			return err
		}
		dirs[name] = filepath.Join(stage, "new")
		if err := os.Mkdir(dirs[name], 0700); err != nil {
			return err
		}
	}
	if err := extract(z, dirs); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, z) //nolint:gosec // özeti doğrulanan kendi arşivimiz
	return err
}
