package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/erkanrzgc/kadran/internal/totp"
)

// ErrTOTPChanged, kodu doğrulanan kurulumun artık yerinde olmadığını söyler:
// kapatılmış, yeniden kurulmuş ya da seçeneği değişmiş.
var ErrTOTPChanged = errors.New("TOTP changed meanwhile")

// SetSessionPolicy, oturum seçeneğini yazar ve yeni kuşağı döner (K-177).
//
// `seen`, kodun doğrulandığı durumdur; yalnız o hâlâ yerindeyse yazılır. TOTP
// kapalıyken imza anahtarı da yok: hiçbir satır eşleşmez.
//
// Kuşak aynı güncellemede artar: eski seçenekle basılmış jetonların hepsi
// düşer. Ayrı adım olsaydı arada kalan bir hata 7 günlük jetonları 8 saatlik
// seçenekte yaşatırdı.
func (s *Store) SetSessionPolicy(ctx context.Context, seen TOTPState, p totp.Policy) (int64, error) {
	if !p.Valid() {
		return 0, fmt.Errorf("unknown session policy %q", p)
	}
	var gen int64
	err := s.db.QueryRowContext(ctx, `
		UPDATE totp SET session_policy = ?, generation = generation + 1
		WHERE id = 1 AND token_key = ? AND generation = ?
		RETURNING generation`, string(p), seen.TokenKey, seen.Generation).Scan(&gen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrTOTPChanged
	}
	if err != nil {
		return 0, fmt.Errorf("could not set the session policy: %w", err)
	}
	return gen, nil
}
