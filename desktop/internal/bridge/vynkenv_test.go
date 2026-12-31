package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/vynk"
)

const vynkValue = "vynk-secret-value"

func vynkHarness(t *testing.T, answer bool) (*harness, *fakeVynk) {
	t.Helper()
	hs := newHarness(t, answer)
	fake := &fakeVynk{values: map[string]string{"DB_PASSWORD": vynkValue}}
	hs.b.deps.Vynk = fake
	return hs, fake
}

func picked(keys string) json.RawMessage {
	return json.RawMessage(`{"id":"r1","keys":[` + keys + `]}`)
}

// Değer yalnız sunucuya giden yükte: kutuda ad, dönüşte hiçbir şey.
func TestVynkValuesReachOnlyTheServer(t *testing.T) {
	for name, run := range map[string]func(*Bridge) (any, error){
		"spec": func(b *Bridge) (any, error) {
			return b.AppCreate(target, json.RawMessage(validSpec()), picked(`"DB_PASSWORD"`))
		},
		"update": func(b *Bridge) (any, error) {
			return b.AppUpdate(target, "blog", json.RawMessage(`{}`), picked(`"DB_PASSWORD"`))
		},
	} {
		hs, fake := vynkHarness(t, true)
		got, err := run(hs.b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Join(fake.asked, " ") != "r1 DB_PASSWORD" {
			t.Errorf("%s: istenen %v", name, fake.asked)
		}
		if box := hs.h.boxes[0].Message + hs.h.boxes[0].Detail; !strings.Contains(box, "DB_PASSWORD") || strings.Contains(box, vynkValue) {
			t.Errorf("%s: kutu %q", name, box)
		}
		sent, _ := json.Marshal(hs.d.calls[0].params[name])
		if !strings.Contains(string(sent), `"DB_PASSWORD":"`+vynkValue+`"`) {
			t.Errorf("%s: değer sunucuya gitmedi", name)
		}
		if back, _ := json.Marshal(got); strings.Contains(string(back), vynkValue) {
			t.Errorf("%s: değer arayüze döndü", name)
		}
	}
}

func TestVynkRefusalSendsNothing(t *testing.T) {
	hs, fake := vynkHarness(t, true)
	fake.err = vynk.ErrDenied
	if _, err := hs.b.AppUpdate(target, "blog", json.RawMessage(`{"domain":"new.example.com"}`), picked(`"DB_PASSWORD"`)); err == nil || err.Error() != "vynk:denied" || hs.d.count() != 0 {
		t.Errorf("ret: %v, %d çağrı", err, hs.d.count())
	}
	// Kutuda vazgeçen kullanıcıya Vynk hiç sormaz.
	hs, fake = vynkHarness(t, false)
	if got, err := hs.b.AppUpdate(target, "blog", json.RawMessage(`{}`), picked(`"DB_PASSWORD"`)); err != nil || !isCancelled(got) || fake.asked != nil {
		t.Errorf("vazgeçme: %v %v %v", got, err, fake.asked)
	}
	// Değerin kendisi kurala uymazsa da istek gitmez, hata değeri taşımaz.
	hs, fake = vynkHarness(t, true)
	fake.values["DB_PASSWORD"] = strings.Repeat(vynkValue, 4000)
	if _, err := hs.b.AppUpdate(target, "blog", json.RawMessage(`{}`), picked(`"DB_PASSWORD"`)); err == nil || strings.Contains(err.Error(), vynkValue) || hs.d.count() != 0 {
		t.Errorf("uzun değer: %d çağrı", hs.d.count())
	}
}

func TestVynkSelectionIsChecked(t *testing.T) {
	for name, tc := range map[string]struct{ update, pick string }{
		"elle de yazılmış": {`{"env":{"DB_PASSWORD":"x"}}`, `{"id":"r1","keys":["DB_PASSWORD"]}`},
		"kaldırılan ad":    {`{"env_remove":["DB_PASSWORD"]}`, `{"id":"r1","keys":["DB_PASSWORD"]}`},
		"iki kez":          {`{}`, `{"id":"r1","keys":["DB_PASSWORD","DB_PASSWORD"]}`},
		"geçersiz ad":      {`{}`, `{"id":"r1","keys":["DB-PASSWORD"]}`},
		"adsız":            {`{}`, `{"id":"r1","keys":[]}`},
		"kimliksiz":        {`{}`, `{"keys":["DB_PASSWORD"]}`},
		"nesne değil":      {`{}`, `"r1"`},
		"env nesne değil":  {`{"env":[]}`, `{"id":"r1","keys":["DB_PASSWORD"]}`},
	} {
		hs, fake := vynkHarness(t, true)
		if _, err := hs.b.AppUpdate(target, "blog", json.RawMessage(tc.update), json.RawMessage(tc.pick)); err == nil || hs.h.boxCount() != 0 || fake.asked != nil || hs.d.count() != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	hs := newHarness(t, true)
	if _, err := hs.b.AppUpdate(target, "blog", json.RawMessage(`{}`), picked(`"DB_PASSWORD"`)); err == nil || err.Error() != "vynk:missing" {
		t.Errorf("Vynk yok: %v", err)
	}
	if _, err := hs.b.VynkEnvRecords(); err == nil || err.Error() != "vynk:missing" {
		t.Errorf("Vynk yokken liste: %v", err)
	}
}

func TestVynkEnvRecords(t *testing.T) {
	hs, fake := vynkHarness(t, true)
	if got, err := hs.b.VynkEnvRecords(); err != nil || len(got) != 1 || got[0].Fields[0] != "DB_PASSWORD" {
		t.Errorf("%v %v", got, err)
	}
	fake.err = vynk.ErrLocked
	if _, err := hs.b.VynkEnvRecords(); err == nil || err.Error() != "vynk:locked" {
		t.Error(err)
	}
}
