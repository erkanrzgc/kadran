package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/imageref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func imageSource(n int) imageref.Source {
	return imageref.Source{Name: "ghcr.io/ben/web", Digest: "sha256:" + fmt.Sprintf("%064x", n), User: "1000"}
}

func TestStagedImageArchiveHoldsOnlyTheDockerfile(t *testing.T) {
	s := newImageStore()
	src := imageSource(1)
	id, err := s.StageImage(src)
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := s.StagedImage(id)
	if !ok {
		t.Fatal("hazırlanan kaynak bulunamadı")
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	tr, names, body := tar.NewReader(zr), []string{}, ""
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
		if h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			body = string(b)
		}
	}
	want, _ := src.Dockerfile()
	if fmt.Sprint(names) != "[image/ image/Dockerfile]" || body != want {
		t.Errorf("arşiv %v, içerik %q, beklenen %q", names, body, want)
	}
}

func TestImageStoreForgetsTheOldest(t *testing.T) {
	s := newImageStore()
	first, _ := s.StageImage(imageSource(0))
	second, _ := s.StageImage(imageSource(1))
	for i := 2; i < maxStagedImages; i++ {
		_, _ = s.StageImage(imageSource(i))
	}
	// Yeniden hazırlanan kaynak en yeni sayılır; düşen ikinci olur.
	_, _ = s.StageImage(imageSource(0))
	_, _ = s.StageImage(imageSource(maxStagedImages))
	if _, ok := s.StagedImage(first); !ok {
		t.Error("yeniden hazırlanan kaynak silindi")
	}
	if _, ok := s.StagedImage(second); ok {
		t.Error("sınır aşıldı ama en eski kaynak duruyor")
	}
	if len(s.files) != maxStagedImages || len(s.order) != maxStagedImages {
		t.Errorf("%d kaynak, %d sıra kaydı; sınır %d", len(s.files), len(s.order), maxStagedImages)
	}
}

// İmaj kaynağı GitHub'a hiç sorulmaz; hazırlanmamışsa derleme düşer.
func TestFetchArchiveServesImagesWithoutGitHub(t *testing.T) {
	svc := &fakeSvc{imageStore: newImageStore()}
	id, _ := svc.StageImage(imageSource(1))
	f := &fetchServer{svc: svc}
	st := &fakeStream{ctx: t.Context()}
	if err := f.FetchArchive(&kadranv1.FetchArchiveRequest{Owner: imageref.Owner, Repo: "web", CommitSha: id}, st); err != nil {
		t.Fatal(err)
	}
	if len(st.sent) < 2 || st.sent[0].GetDecision() != kadranv1.FetchArchiveResponse_DECISION_ARCHIVE || len(st.sent[1].GetChunk()) == 0 {
		t.Errorf("gönderilenler: %v", st.sent)
	}
	st = &fakeStream{ctx: t.Context()}
	err := f.FetchArchive(&kadranv1.FetchArchiveRequest{Owner: imageref.Owner, Repo: "web", CommitSha: "f" + id[1:]}, st)
	if status.Code(err) != codes.NotFound || len(st.sent) != 1 {
		t.Errorf("bilinmeyen kaynak: %v, %d ileti", err, len(st.sent))
	}
	if n := svc.decideCalls.Load(); n != 0 || svc.tarCalls != 0 {
		t.Errorf("GitHub'a soruldu: %d karar, %d arşiv", n, svc.tarCalls)
	}
}
