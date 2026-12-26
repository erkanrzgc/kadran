package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/erkanrzgc/kadran/internal/totp"
)

// ErrTOTPDisabled, işlemin açık bir TOTP istediğini söyler.
var ErrTOTPDisabled = errors.New("TOTP is not enabled")

// SetSessionPolicy, oturum seçeneğini yazar ve yeni kuşağı döner (K-177).
//
// Kuşak aynı güncellemede artar: eski seçenekle basılmış jetonların hepsi
// düşer. Ayrı adım olsaydı arada kalan bir hata 7 günlük jetonları 8 saatlik
// seçenekte yaşatırdı.
func (s *Store) SetSessionPolicy(ctx context.Context, p totp.Policy) (int64, error) {
	if !p.Valid() {
		return 0, fmt.Errorf("unknown session policy %q", p)
	}
	var gen int64
	err := s.db.QueryRowContext(ctx, `
		UPDATE totp SET session_policy = ?, generation = generation + 1
		WHERE id = 1 AND secret IS NOT NULL
		RETURNING generation`, string(p)).Scan(&gen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrTOTPDisabled
	}
	if err != nil {
		return 0, fmt.Errorf("could not set the session policy: %w", err)
	}
	return gen, nil
}
