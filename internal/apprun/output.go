package apprun

import (
	"bytes"

	"github.com/erkanrzgc/kadran/internal/execclient"
)

// maxResult, sonuç satırının değerden sonraki en uzun hâli.
const maxResult = 256

// splitter, stdout'u olduğu gibi aktarır ve "<değer> …" satırını ayıklar. Satır
// değerle başlamadığı belli olur olmaz bekletilmeden gider: satır sonu yazmayan
// ilerleme çubukları da canlı görünür.
type splitter struct {
	token string
	sink  execclient.LogSink
	// found, ilk sonuç satırının değerden sonrası.
	found *string

	// held, satır başında henüz karar verilemeyen baytlar.
	held []byte
	// passing: bu satırın değerle başlamadığı belli.
	passing bool
}

func (s *splitter) write(data []byte) error {
	var out []byte
	for _, b := range data {
		if s.passing {
			out = append(out, b)
			s.passing = b != '\n'
			continue
		}
		s.held = append(s.held, b)
		if s.isResult() {
			if b == '\n' {
				if s.found == nil {
					line := string(bytes.TrimSuffix(s.held[len(s.token)+1:], []byte("\n")))
					s.found = &line
				}
				s.held = nil
			}
			continue
		}
		out = append(out, s.held...)
		s.passing = b != '\n'
		s.held = nil
	}
	if len(out) == 0 {
		return nil
	}
	return s.sink(out, false)
}

// isResult, eldekinin sonuç satırı olduğunu ya da olabileceğini söyler.
func (s *splitter) isResult() bool {
	prefix := s.token + " "
	if len(s.held) < len(prefix) {
		return bytes.HasPrefix([]byte(prefix), s.held)
	}
	return bytes.HasPrefix(s.held, []byte(prefix)) && len(s.held) <= len(prefix)+maxResult
}
