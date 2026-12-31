package gitlab

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"regexp"
	"time"

	"github.com/erkanrzgc/kadran/internal/github"
)

const stateVersion = 1

// tokenPattern, gitlab.com'un kişisel anahtar biçimi. Boşluk ve satır sonu
// geçemez: değer bir HTTP başlığına yazılır.
var tokenPattern = regexp.MustCompile(`^glpat-[A-Za-z0-9_.-]{16,400}$`)

var errState = errors.New("gitlab: the saved connection is unreadable")

// state, diskteki bağlantı (0600, yalnız kadran-git okur).
type state struct {
	Version     int       `json:"version"`
	Token       string    `json:"token"`
	ExpiresAt   time.Time `json:"expires_at"` // sıfırsa GitLab söylemedi
	ConnectedAt time.Time `json:"connected_at"`
}

// loadState her istekte diskten okur: anahtarı ayrı bir süreç (-gitlab-connect)
// yazıyor ve çalışan hizmet onu yeniden başlamadan görmeli.
func loadState(path string) (state, bool) {
	data, err := github.ReadStateFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state{}, false
	}
	var s state
	if err == nil && (json.Unmarshal(data, &s) != nil || s.Version != stateVersion || !tokenPattern.MatchString(s.Token)) {
		err = errState
	}
	if err != nil {
		slog.Error("gitlab connection could not be read, continuing without it", "error", err)
		return state{}, false
	}
	return s, true
}

func saveState(path string, s state) error {
	data, err := json.Marshal(s) //nolint:gosec // G117: anahtar bu dosyada bilerek duruyor (0600, yalnız kadran-git okur)
	if err != nil {
		return err
	}
	return github.WriteStateFile(path, data)
}
