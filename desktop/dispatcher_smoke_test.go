//go:build windows && smoke

package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Sahte sunucuya aynı anda giden çok istek takılmaz: istekler ve yanıtlar iki
// ayrı boruda akar; yazan, yanıtı okuyanı bekletirse iki boru da dolar ve
// ikisi birbirini bekler.
func TestManyCallsAtOnceDoNotStall(t *testing.T) {
	script, err := filepath.Abs("test/fixtures/fake-sidecar.mjs")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KADRAN_SMOKE_SIDECAR", script)
	d := newDispatcher(func(s string) { t.Error(s) })
	defer d.Close()

	var wg sync.WaitGroup
	for range 400 {
		wg.Go(func() {
			if _, failure := d.Dispatch(context.Background(), "audit.list", json.RawMessage(`{"target":"fake@test","limit":100}`)); failure != nil {
				t.Error(failure.Data)
			}
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("istekler takıldı")
	}
}
