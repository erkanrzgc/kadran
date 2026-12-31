package bridge

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/erkanrzgc/kadran/desktop/internal/appearance"
	"github.com/erkanrzgc/kadran/desktop/internal/confirm"
	"github.com/erkanrzgc/kadran/internal/sidecar"
)

type call struct {
	method string
	params map[string]any
}

// fakeDispatcher, çağrıları kaydeder ve hazır yanıt döner.
type fakeDispatcher struct {
	mu      sync.Mutex
	calls   []call
	fail    *sidecar.Error
	results map[string]any
	// blockMethod doluysa o yontem unblock kapanana dek doner; started, cagri
	// iceri girince sinyal verir.
	blockMethod string
	unblock     chan struct{}
	started     chan struct{}
}

func (f *fakeDispatcher) Dispatch(ctx context.Context, method string, params json.RawMessage) (any, *sidecar.Error) {
	if ctx.Err() != nil {
		return nil, &sidecar.Error{Message: ctx.Err().Error()}
	}
	var p map[string]any
	_ = json.Unmarshal(params, &p)
	f.mu.Lock()
	f.calls = append(f.calls, call{method: method, params: p})
	block := f.blockMethod == method && f.unblock != nil
	f.mu.Unlock()
	if block {
		f.started <- struct{}{}
		<-f.unblock
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	if r, ok := f.results[method]; ok {
		return r, nil
	}
	return map[string]any{"ok": method}, nil
}

func (f *fakeDispatcher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// fakeHost, onay kutularını kaydeder; hold açıksa kutu, release kapanana
// dek yanıt vermez.
type fakeHost struct {
	mu        sync.Mutex
	boxes     []confirm.Box
	answer    bool
	err       error // nil değilse Confirm (answer, err) döner
	hold      chan struct{}
	shown     chan struct{}
	looks     []appearance.WindowLook
	clipboard string
	opened    []string
	actions   []string
	notified  []string
	notifyErr error
	// file, OpenFile'ın verdiği ve SaveFile'ın yazdığı dosya.
	file     []byte
	saveFile bool
	// onLook, SetLook çağrıldığı anda koşar (sıra testleri için).
	onLook func()
}

func (h *fakeHost) Minimise()       { h.actions = append(h.actions, "minimise") }
func (h *fakeHost) ToggleMaximise() { h.actions = append(h.actions, "maximise") }
func (h *fakeHost) Close()          { h.actions = append(h.actions, "close") }
func (h *fakeHost) SetLook(l appearance.WindowLook) {
	if h.onLook != nil {
		h.onLook()
	}
	h.looks = append(h.looks, l)
}
func (h *fakeHost) SetClipboard(text string) error {
	h.clipboard = text
	return nil
}
func (h *fakeHost) Notify(title, body string) error {
	h.notified = append(h.notified, title+"|"+body)
	return h.notifyErr
}
func (h *fakeHost) SaveFile(_ string, body []byte) (bool, error) {
	if h.saveFile {
		h.file = body
	}
	return h.saveFile, nil
}
func (h *fakeHost) OpenFile(int64) ([]byte, error) { return h.file, nil }
func (h *fakeHost) OpenURL(url string) error {
	h.opened = append(h.opened, url)
	return nil
}
func (h *fakeHost) Confirm(box confirm.Box) (bool, error) {
	h.mu.Lock()
	h.boxes = append(h.boxes, box)
	hold, shown := h.hold, h.shown
	h.mu.Unlock()
	if shown != nil {
		shown <- struct{}{}
	}
	if hold != nil {
		<-hold
	}
	return h.answer, h.err
}

func (h *fakeHost) boxCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.boxes)
}

type harness struct {
	b    *Bridge
	d    *fakeDispatcher
	h    *fakeHost
	dir  string
	warn []string
}

func newHarness(t *testing.T, answer bool) *harness {
	t.Helper()
	hs := &harness{d: &fakeDispatcher{results: map[string]any{}}, h: &fakeHost{answer: answer}, dir: t.TempDir()}
	hs.b = New(Deps{
		Dispatcher: hs.d,
		Host:       hs.h,
		Settings:   appearance.Store{Dir: hs.dir},
		Material:   func() appearance.Material { return appearance.Accent },
		Warn:       func(m string) { hs.warn = append(hs.warn, m) },
	})
	return hs
}

func (hs *harness) language(t *testing.T, lang string) {
	t.Helper()
	if _, err := hs.b.deps.Settings.Save(json.RawMessage(`{"version":2,"language":"` + lang + `"}`)); err != nil {
		t.Fatal(err)
	}
}
