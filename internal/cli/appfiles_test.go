package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
)

type filesRPC struct {
	kadranv1.KadranServiceClient
	list *kadranv1.ListAppFilesResponse
	msgs []*kadranv1.ReadAppFileResponse
}

func (r *filesRPC) ListAppFiles(context.Context, *kadranv1.ListAppFilesRequest, ...grpc.CallOption) (*kadranv1.ListAppFilesResponse, error) {
	return r.list, nil
}

func (r *filesRPC) ReadAppFile(context.Context, *kadranv1.ReadAppFileRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[kadranv1.ReadAppFileResponse], error) {
	return &readStream{msgs: r.msgs}, nil
}

type readStream struct {
	grpc.ClientStream
	msgs []*kadranv1.ReadAppFileResponse
}

func (s *readStream) Recv() (*kadranv1.ReadAppFileResponse, error) {
	if len(s.msgs) == 0 {
		return nil, io.EOF
	}
	m := s.msgs[0]
	s.msgs = s.msgs[1:]
	return m, nil
}

func TestListAppFilesEscapesNames(t *testing.T) {
	c, out, errOut := newTestCLI("")
	rpc := &filesRPC{list: &kadranv1.ListAppFilesResponse{Hidden: 4, Files: []*kadranv1.AppFile{
		{Name: "şifre.txt", Kind: "file", SizeBytes: 12}, {Name: "kayıtlar", Kind: "dir", SizeBytes: 4096},
		{Name: "a\x1b[2Jb\u202e", Kind: "link"},
	}}}
	if err := c.listAppFiles(t.Context(), rpc, &kadranv1.ListAppFilesRequest{Path: "/data"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.ContainsAny(got, "\x1b\u202e") || !strings.Contains(got, `"a\x1b[2Jb\u202e"`) {
		t.Errorf("dosya adı terminale ham gitti: %q", got)
	}
	if !strings.Contains(got, "şifre.txt") || !strings.Contains(got, "kayıtlar/") || strings.Contains(got, "4096") {
		t.Errorf("liste: %s", got)
	}
	if !strings.Contains(errOut.String(), "4 more") {
		t.Errorf("gösterilmeyenler söylenmedi: %q", errOut)
	}
}

func TestDownloadVerifiesBeforeWriting(t *testing.T) {
	sum := sha256.Sum256([]byte("merhaba"))
	good := hex.EncodeToString(sum[:])
	for name, tc := range map[string]struct {
		msgs []*kadranv1.ReadAppFileResponse
		want string
	}{
		"doğru":       {[]*kadranv1.ReadAppFileResponse{{Data: []byte("mer")}, {Data: []byte("haba"), Sha256: good}}, ""},
		"yarım kaldı": {[]*kadranv1.ReadAppFileResponse{{Data: []byte("mer")}}, "NOT saved"},
		"bozuk":       {[]*kadranv1.ReadAppFileResponse{{Data: []byte("merhabA"), Sha256: good}}, "NOT saved"},
		"çok büyük":   {[]*kadranv1.ReadAppFileResponse{{Data: make([]byte, maxDownload)}, {Data: []byte("x")}}, "more than 5 MB"},
	} {
		c, _, _ := newTestCLI("")
		local := filepath.Join(t.TempDir(), "a")
		err := c.downloadAppFile(t.Context(), &filesRPC{msgs: tc.msgs}, &kadranv1.ReadAppFileRequest{}, local)
		data, readErr := os.ReadFile(local)
		if tc.want == "" {
			if err != nil || string(data) != "merhaba" {
				t.Errorf("%s: %q %v", name, data, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) || !errors.Is(readErr, os.ErrNotExist) {
			t.Errorf("%s: %v, dosya %v", name, err, readErr)
		}
	}
}

func TestDownloadNeverReplacesAFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("var.txt", []byte("eski"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := localName("/data/var.txt", ""); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("var olan ad: %v", err)
	}
	// Denetimden sonra beliren dosya da ezilmez.
	if err := writeNew("var.txt", []byte("yeni")); err == nil {
		t.Error("dosya ezildi")
	}
	if data, _ := os.ReadFile("var.txt"); string(data) != "eski" {
		t.Errorf("içerik değişti: %q", data)
	}
	for _, bad := range []string{"/", "/data/", `/data/..\..\x`, "/data/a:b", "/data/a\nb", "/data/.."} {
		if name, err := localName(bad, ""); err == nil && name != "data" {
			t.Errorf("%q → %q", bad, name)
		}
	}
	if name, err := localName("/data/a:b", "c.txt"); err != nil || name != "c.txt" {
		t.Errorf("-o: %q %v", name, err)
	}
}

func TestAppFilesArguments(t *testing.T) {
	for _, args := range [][]string{{}, {"web", "/a", "x", "y"}, {"-o", "a", "web"}, {"-get", "/a", "web", "x", "y"}} {
		c, _, _ := newTestCLI("")
		if code := c.runAppFiles(t.Context(), args); code != ExitUsage {
			t.Errorf("%q çıkış %d", args, code)
		}
	}
}
