package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// trusted, denemenin yalnız kararını alır; ne yazılacağı find'ın listesinden
// gelir. Denemeler yabancı imaj koşturur: sonuç dosyasına güvenilmez.
func trusted(updates []Update, results []Result) ([]Result, error) {
	byID := map[string]Update{}
	for _, u := range updates {
		byID[u.ID] = u
	}
	out := make([]Result, 0, len(results))
	for _, r := range results {
		u, ok := byID[r.ID]
		if !ok {
			return nil, fmt.Errorf("the results name %q, which is not in the updates or is there twice", r.ID)
		}
		delete(byID, r.ID)
		if _, _, err := lookup(r.ID); err != nil {
			return nil, err
		}
		out = append(out, Result{Update: u, OK: r.OK, Note: r.Note, Seconds: r.Seconds})
	}
	return out, nil
}

// apply, geçen tarifleri dosyaya yazar ve özeti hazırlar.
func apply(root, summary string, results []Result) error {
	slices.SortFunc(results, func(a, b Result) int { return strings.Compare(a.ID, b.ID) })
	for _, r := range results {
		if !r.OK {
			continue
		}
		path := recipePath(root, r.ID)
		raw, err := os.ReadFile(path) //nolint:gosec // deponun kendi dosyası
		if err != nil {
			return err
		}
		if raw, err = rewrite(raw, r.Changes); err != nil {
			return fmt.Errorf("%s: %w", r.ID, err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil { //nolint:gosec // deponun kendi dosyası
			return err
		}
	}
	return os.WriteFile(summary, []byte(describe(results)), 0o644) //nolint:gosec // gizli değil
}

// describe, birleştirme isteğinin metni. Konteyner günlükleri buraya girmez:
// onları imajın sahibi yazar.
func describe(results []Result) string {
	var big, small, failed []string
	for _, r := range results {
		if !r.OK {
			reason, _, _ := strings.Cut(r.Note, "\n")
			failed = append(failed, fmt.Sprintf("- **%s**: %s", r.ID, plain(reason)))
			continue
		}
		for _, c := range r.Changes {
			jumped, known := c.jump()
			now := version(c.OldVersion)
			if c.Gone {
				now += " (removed from the registry; only the new image was tried)"
			}
			line := fmt.Sprintf("| %s | %s | %s | %s |", r.ID, plain(c.Image), now, version(c.Pin.Version))
			switch {
			case jumped && known:
				big = append(big, line)
			case !known:
				small = append(small, line+" not known |")
			default:
				small = append(small, line+" no |")
			}
		}
	}
	var b strings.Builder
	b.WriteString("Each app below was opened with today's image, given data, moved to the new image with the same disks, then recreated once more. " +
		"It opened every time and the data was still there. Nobody signed in or used the app: read the notes of the big jumps.\n")
	table := func(title, head string, lines []string) {
		if len(lines) == 0 {
			return
		}
		columns := strings.Count(head, "|") - 1
		fmt.Fprintf(&b, "\n### %s\n\n%s\n%s\n%s\n", title, head, "|"+strings.Repeat(" --- |", columns), strings.Join(lines, "\n"))
	}
	table("Major version jumps", "| App | Image | Now | New |", big)
	table("Other updates", "| App | Image | Now | New | Major jump |", small)
	if len(failed) > 0 {
		fmt.Fprintf(&b, "\n### Not updated: the trial failed\n\n%s\n\nThe containers' last lines are in the job's files.\n", strings.Join(failed, "\n"))
	}
	b.WriteString("\n### Before this is merged\n\nThe servers build from the `catalog` branch, which this pull request does not touch: run `gen write`, commit there, then `gen pin` on this branch " +
		"(`internal/catalog/gen`). Until then the apps keep installing today's versions.\n")
	return b.String()
}

func version(v string) string {
	if v == "" {
		return "?"
	}
	return plain(v)
}

// plain, dışarıdan gelen metni biçimsiz ve kimseyi anmadan yazar.
func plain(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune("`|@<>[]", r) {
			return ' '
		}
		return r
	}, text)
	if runes := []rune(text); len(runes) > 200 {
		text = string(runes[:200])
	}
	return "`" + strings.TrimSpace(text) + "`"
}
