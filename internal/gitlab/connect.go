package gitlab

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/erkanrzgc/kadran/internal/github"
)

// Bağlanmanın kullanıcıya söylenen sonuçları.
var (
	ErrBadToken = errors.New("gitlab: not a personal access token")
	ErrRejected = errors.New("gitlab: token rejected")
	ErrTooBroad = errors.New("gitlab: the token is not a fine-grained one")
)

// granularScope, ince ayarlı anahtarın kapsam adı; eski anahtarlarda
// api, read_api gibi hesabın tamamını kapsayan adlar durur.
const granularScope = "granular"

// ValidToken, değerin kişisel erişim anahtarı biçiminde olduğunu söyler.
func ValidToken(token string) bool { return tokenPattern.MatchString(token) }

// Connect anahtarı GitLab'a sorar ve geçerliyse saklar; değilse eskisi kalır.
//
// Üç okuma izni anahtarın kendi bilgisini okumaya yetmez: GitLab o zaman eksik
// izni adıyla söyler ve bu, anahtarın hem geçerli hem ince ayarlı olduğunu
// gösterir. Eski tür anahtar reddedilir: hesabın bütün projelerini açardı.
func (s *Service) Connect(ctx context.Context, token string) error {
	if !ValidToken(token) {
		return ErrBadToken
	}
	var self struct {
		Scopes    []string `json:"scopes"`
		ExpiresAt string   `json:"expires_at"`
	}
	next := state{Version: stateVersion, Token: token, ConnectedAt: s.now().UTC()}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := s.send(ctx, "/personal_access_tokens/self", token)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return ErrRejected
	case http.StatusForbidden:
		body, err := readBody(resp.Body)
		if err != nil {
			return err
		}
		if !bytes.Contains(body, []byte("insufficient_granular_scope")) {
			return errFailed
		}
		return saveState(s.path, next)
	}
	if err := statusError(resp); err != nil {
		return err
	}
	if err := decode(resp.Body, &self); err != nil {
		return err
	}
	if len(self.Scopes) != 1 || self.Scopes[0] != granularScope {
		return ErrTooBroad
	}
	if self.ExpiresAt != "" {
		// "Anahtar o tarihte UTC gece yarısı biter" (GitLab belgesi).
		if next.ExpiresAt, err = time.Parse(time.DateOnly, self.ExpiresAt); err != nil {
			return errResponse
		}
	}
	return saveState(s.path, next)
}

// Disconnect anahtarı sunucudan siler; zaten yoksa hata değildir.
func (s *Service) Disconnect() error { return github.RemoveStateFile(s.path) }
