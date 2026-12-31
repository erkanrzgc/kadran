package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/erkanrzgc/kadran/internal/github"
)

const (
	defaultBase = "https://gitlab.com"
	apiPath     = "/api/v4"
	// requestTimeout JSON isteklerinin tamamı içindir. Arşivin toplam süresi
	// sınırlı değil, çağıranın bağlamı keser.
	requestTimeout = 20 * time.Second
	// headerTimeout: GitLab arşivi istek gelince üretir.
	headerTimeout = time.Minute
	// maxJSONBody: 100 dallık yanıt commit iletilerinin tamamını da taşır.
	maxJSONBody = 8 << 20
)

// Sabit metinler: yanıt gövdesi, adres ya da anahtar hiçbirine girmez.
var (
	errFailed    = errors.New("gitlab: request failed")
	errTransport = errors.New("gitlab: transport failed")
	errResponse  = errors.New("gitlab: invalid response")
)

func newHTTP() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: headerTimeout,
		},
		// İzlenseydi anahtar GitLab'ın gösterdiği başka adrese taşınabilirdi.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// send, api yoluna GET atar; token boşsa anonimdir. path, çağıranın
// doğrulanmış ve kaçırılmış parçalardan kurduğu yoldur.
func (s *Service) send(ctx context.Context, path, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+apiPath+path, nil)
	if err != nil {
		return nil, errTransport
	}
	req.Header.Set("User-Agent", "kadran")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errTransport
	}
	return resp, nil
}

// statusError, 2xx dışını kadran-git'in GitHub ile ortak hatalarına çevirir.
func statusError(resp *http.Response) error {
	switch code := resp.StatusCode; code {
	case http.StatusUnauthorized:
		return github.ErrUnauthorized
	case http.StatusForbidden:
		return github.ErrForbidden
	case http.StatusNotFound:
		return github.ErrNotFound
	case http.StatusMovedPermanently, http.StatusPermanentRedirect:
		return github.ErrMoved
	case http.StatusTooManyRequests:
		if n, err := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); err == nil && n > 0 {
			return &github.RateLimitError{Delay: time.Duration(n) * time.Second}
		}
		return github.ErrRateLimited
	default:
		if code < 200 || code > 299 {
			return errFailed
		}
		return nil
	}
}

func readBody(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxJSONBody+1))
	if err != nil {
		return nil, errTransport
	}
	if len(data) > maxJSONBody {
		return nil, errResponse
	}
	return data, nil
}

func decode(r io.Reader, out any) error {
	data, err := readBody(r)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, out) != nil {
		return errResponse
	}
	return nil
}
