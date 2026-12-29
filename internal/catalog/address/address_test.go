package address

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type fakeRPC struct {
	kadranv1.KadranServiceClient
	spec *kadranv1.AppSpec
	err  error
}

func (f fakeRPC) GetApp(context.Context, *kadranv1.GetAppRequest, ...grpc.CallOption) (*kadranv1.GetAppResponse, error) {
	return &kadranv1.GetAppResponse{App: &kadranv1.App{Spec: f.spec}}, f.err
}

func TestMove(t *testing.T) {
	recipe, ok := catalog.Find("n8n")
	if !ok {
		t.Fatal("n8n tarifi yok")
	}
	want := recipe.AddressEnv("new.example.com")
	if len(want) == 0 {
		t.Fatal("n8n adresini ayarında taşımıyor; başka tarif seçilmeli")
	}
	store := &kadranv1.AppSpec{AppId: "n8n", Domain: "old.example.com", GitHost: catalog.GitHost, GitOwner: catalog.GitOwner,
		GitRepo: catalog.GitRepo, GitBranch: catalog.GitBranch, DockerfilePath: recipe.DockerfilePath()}
	store.Env = map[string]string{"OTHER": ""}
	for k := range want {
		store.Env[k] = ""
	}
	removed := proto.CloneOf(store)
	removed.Env = nil
	other := proto.CloneOf(store)
	other.GitBranch = "main"
	var key string
	for k := range want {
		key = k
	}

	for name, tc := range map[string]struct {
		spec *kadranv1.AppSpec
		req  *kadranv1.UpdateAppRequest
		size int
	}{
		"mağaza uygulaması":   {store, &kadranv1.UpdateAppRequest{Domain: proto.String("new.example.com")}, len(want)},
		"aynı alan adı":       {store, &kadranv1.UpdateAppRequest{Domain: proto.String("old.example.com")}, 0},
		"alan adı kalkıyor":   {store, &kadranv1.UpdateAppRequest{Domain: proto.String("")}, 0},
		"alan adı değişmiyor": {store, &kadranv1.UpdateAppRequest{}, 0},
		"mağazadan değil":     {other, &kadranv1.UpdateAppRequest{Domain: proto.String("new.example.com")}, 0},
		"önceden silinmiş":    {removed, &kadranv1.UpdateAppRequest{Domain: proto.String("new.example.com")}, 0},
		"unset_env":           {store, &kadranv1.UpdateAppRequest{Domain: proto.String("new.example.com"), UnsetEnv: []string{key}}, len(want) - 1},
		"kullanıcı siliyor":   {store, &kadranv1.UpdateAppRequest{Domain: proto.String("new.example.com"), EnvRemove: []string{key}}, len(want) - 1},
	} {
		moved, err := Move(t.Context(), fakeRPC{spec: tc.spec}, tc.req)
		if err != nil || moved != (tc.size > 0) || len(tc.req.GetEnv()) != tc.size {
			t.Errorf("%s: taşındı %v, hata %v, ortam %v", name, moved, err, tc.req.GetEnv())
		}
	}

	req := &kadranv1.UpdateAppRequest{Domain: proto.String("new.example.com"), Env: map[string]string{key: "benim"}}
	if _, err := Move(t.Context(), fakeRPC{spec: store}, req); err != nil || req.GetEnv()[key] != "benim" {
		t.Errorf("kullanıcının değeri ezildi: %v, hata %v", req.GetEnv(), err)
	}
	if _, err := Move(t.Context(), fakeRPC{err: errors.New("yok")}, &kadranv1.UpdateAppRequest{Domain: proto.String("x.example.com")}); err == nil {
		t.Error("okunamayan uygulama sessizce geçildi")
	}
}
