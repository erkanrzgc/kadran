package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	maxLog       = 256 << 10
	maxRecent    = 100
	maxChanges   = 50 // maxRecent içinde değişikliklere ayrılan yer
	maxAgentName = 40
)

// Outcome, işin sonucu.
type Outcome string

// Started yazılıp sonu gelmeyen iş, Kadran'ın o iş bitmeden kapandığını da anlatabilir.
const (
	Started Outcome = "started"
	Done    Outcome = "done"
	Failed  Outcome = "failed"
	Denied  Outcome = "denied"
)

// Entry, yardımcının bir işi. Aynı ID ikinci kez yazılırsa işin yeni durumudur.
type Entry struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
	// Agent, yardımcının kendi söylediği ad: kanıt değildir.
	Agent   string  `json:"agent"`
	Tool    string  `json:"tool"`
	App     string  `json:"app,omitempty"`
	Outcome Outcome `json:"outcome"`
	// Change, sunucuyu değiştirmeye başlamış iş. Ayrı dosyada durur: okumalar ve
	// reddedilen denemeler onu kayıttan düşüremez.
	Change bool `json:"change,omitempty"`
}

func (s Store) log(target string) string     { return s.file(target, ".log") }
func (s Store) changes(target string) string { return s.file(target, ".changes.log") }

// Append, işi tek yazmayla ekler: aynı anda iki yardımcı yazabilir. Dolan kayıt
// bir kez saklanır, daha eskisi silinir.
func (s Store) Append(target string, e Entry) error {
	e.Agent = cleanName(e.Agent)
	if !appPattern.MatchString(e.App) {
		e.App = ""
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("could not create the agents folder: %w", err)
	}
	path := s.log(target)
	if e.Change {
		path = s.changes(target)
	}
	if info, err := os.Stat(path); err == nil && info.Size() >= maxLog {
		// Öteki süreç aynı anda taşıdıysa ya da dosya açıksa bir sonraki iş dener.
		_ = os.Rename(path, path+".old")
	}
	return retry(func() error {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(append(raw, '\n'))
		return errors.Join(err, f.Close())
	})
}

// Recent, en yeni işler, yenisi önde. Son değişiklikler her zaman içindedir.
func (s Store) Recent(target string) ([]Entry, error) {
	changes, err := readLog(s.changes(target))
	if err != nil {
		return nil, err
	}
	rest, err := readLog(s.log(target))
	if err != nil {
		return nil, err
	}
	changes = changes[:min(len(changes), maxChanges)]
	// Boşken de nil değil: masaüstü listeyi bekler.
	list := append(append([]Entry{}, changes...), rest[:min(len(rest), maxRecent-len(changes))]...)
	slices.SortStableFunc(list, func(a, b Entry) int { return b.At.Compare(a.At) })
	return list, nil
}

// readLog, bir kaydın işleri, yenisi önde. Bozuk satır atlanır.
func readLog(current string) ([]Entry, error) {
	list, at := []Entry{}, map[string]int{}
	for _, path := range []string{current + ".old", current} {
		raw, err := readFile(path, 2*maxLog)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("could not read what the agents did: %w", err)
		}
		lines := bufio.NewScanner(bytes.NewReader(raw))
		lines.Buffer(nil, 2*maxLog+1)
		for lines.Scan() {
			var e Entry
			if json.Unmarshal(lines.Bytes(), &e) != nil || e.ID == "" {
				continue
			}
			if i, seen := at[e.ID]; seen {
				list[i].Outcome = e.Outcome
				continue
			}
			at[e.ID] = len(list)
			list = append(list, e)
		}
	}
	slices.Reverse(list)
	return list, nil
}

// cleanName, yardımcının söylediği adı tek satırlık kısa metne indirir.
func cleanName(name string) string {
	clean := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))))
	return string(clean[:min(len(clean), maxAgentName)])
}
