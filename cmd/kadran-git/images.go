package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"slices"
	"sync"

	"github.com/erkanrzgc/kadran/internal/github"
	"github.com/erkanrzgc/kadran/internal/gitlab"
	"github.com/erkanrzgc/kadran/internal/imageref"
)

// maxStagedImages, bellekte tutulan imaj kaynağı sayısı. kadrand her
// derlemeden hemen önce yeniden verir; eskisi düşerse derleme düşer.
const maxStagedImages = 32

// imageStore, imajdan kurulan uygulamaların Dockerfile'ları (K-200). Yalnız
// bellekte: jetonların yanına, diske hiçbir şey yazılmaz.
type imageStore struct {
	mu    sync.Mutex
	files map[string]string
	order []string
}

func newImageStore() *imageStore { return &imageStore{files: map[string]string{}} }

// StageImage, kaynağı hazırlar ve derlemede kullanılacak kimliği döner.
func (s *imageStore) StageImage(src imageref.Source) (string, error) {
	file, err := src.Dockerfile()
	if err != nil {
		return "", err
	}
	id, err := src.Commit()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = append(slices.DeleteFunc(s.order, func(o string) bool { return o == id }), id)
	s.files[id] = file
	if len(s.order) > maxStagedImages {
		delete(s.files, s.order[0])
		s.order = s.order[1:]
	}
	return id, nil
}

// StagedImage, hazırlanmış kaynağı GitHub arşivi biçiminde döner: tek kök dizin
// ve içinde Dockerfile. Yürütücü başka biçimi kabul etmez.
func (s *imageStore) StagedImage(id string) ([]byte, bool) {
	s.mu.Lock()
	file, ok := s.files[id]
	s.mu.Unlock()
	if !ok {
		return nil, false
	}
	archive, err := imageArchive(file)
	return archive, err == nil
}

func imageArchive(file string) ([]byte, error) {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{Name: "image/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
		return nil, err
	}
	if err := tw.WriteHeader(&tar.Header{Name: "image/Dockerfile", Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(file))}); err != nil {
		return nil, err
	}
	if _, err := tw.Write([]byte(file)); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// broker, iki sunucunun arkasındaki hizmet: GitHub, GitLab, imaj kaynakları ve
// hazırlanan derlemeler.
type broker struct {
	*github.Service
	gitlab *gitlab.Service
	*imageStore
	*buildStore
}
