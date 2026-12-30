// Package registry, herkese açık bir Docker imajını kayıt defterinden okur
// (K-200): etiketin özeti, işlemciler ve imajın kendi ayarı. Katman indirmez,
// parola bilmez. İstemcide çalışır; sunucu internete çıkmaz.
package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/imageref"
)

const (
	timeout = 30 * time.Second
	maxBody = 8 << 20

	hubHost = "registry-1.docker.io"
	// hubMirror, Docker Hub'ın içeriğini kotasız veren ayna. Özet Hub'dan
	// alınır, aynadan gelen içerik o özetle doğrulanır.
	hubMirror = "mirror.gcr.io"

	accept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
		"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
)

// ErrNotFound, imajın olmadığını ya da herkese açık olmadığını söyler: kayıt
// defterleri ikisini ayırt ettirmez.
var ErrNotFound = errors.New("no such public image")

var challengePart = regexp.MustCompile(`(\w+)="([^"]*)"`)

// Image, bir imaj sürümünün kurmadan önce bilinmesi gereken yanları.
type Image struct {
	Digest string
	// Archs, Linux işlemcileri ("amd64", "arm64").
	Archs []string
	// User, imajın USER satırı; boşsa root.
	User string
	// Ports, imajın bildirdiği TCP portları, küçükten büyüğe.
	Ports []uint32
	// Volumes, imajın kalıcı saydığı yollar.
	Volumes []string
}

// Client, kayıt defterlerine bağlanır.
type Client struct {
	http *http.Client
	// base, testlerin araya girdiği yer: ana makineyi adrese çevirir.
	base func(host string) string
}

// New, gerçek kayıt defterlerine https ile bağlanan istemci.
func New() *Client {
	return &Client{http: &http.Client{Timeout: timeout, CheckRedirect: onlyHTTPS}, base: func(host string) string { return "https://" + host }}
}

// NewAt, bütün kayıt defterlerini tek adrese yönelten istemci (testler için).
func NewAt(base string, hc *http.Client) *Client {
	hc.CheckRedirect = onlyHTTPS
	return &Client{http: hc, base: func(string) string { return base }}
}

func onlyHTTPS(r *http.Request, via []*http.Request) error {
	if r.URL.Scheme != "https" || len(via) > 5 {
		return errors.New("refusing the redirect")
	}
	return nil
}

type manifest struct {
	Manifests []struct {
		Digest   string `json:"digest"`
		Platform struct {
			OS   string `json:"os"`
			Arch string `json:"architecture"`
		} `json:"platform"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
}

type imageConfig struct {
	Arch   string `json:"architecture"`
	Config struct {
		User         string              `json:"User"`
		ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		Volumes      map[string]struct{} `json:"Volumes"`
	} `json:"config"`
}

// Digest, etiketin şu an gösterdiği özet. Ad zaten özetliyse onu döner.
func (c *Client) Digest(ctx context.Context, ref imageref.Ref) (string, error) {
	if ref.Digest != "" {
		return ref.Digest, nil
	}
	resp, err := c.fetch(ctx, http.MethodHead, apiHost(ref), ref.Path, "manifests/"+ref.Tag)
	if err != nil {
		return "", describe(ref, err)
	}
	_ = resp.Body.Close()
	if d := resp.Header.Get("Docker-Content-Digest"); imageref.ValidDigest(d) {
		return d, nil
	}
	return "", describe(ref, errors.New("the registry did not name the version"))
}

// Inspect, imajı kurmadan önce okur. Kullanıcı, port ve diskler sunucunun
// işlemcisine (arch) ait sürümden gelir: iki sürümün ayarı farklı olabilir.
func (c *Client) Inspect(ctx context.Context, ref imageref.Ref, arch string) (Image, error) {
	digest, err := c.Digest(ctx, ref)
	if err != nil {
		return Image{}, err
	}
	img := Image{Digest: digest}
	var m manifest
	if err := c.read(ctx, ref, "manifests/", digest, &m); err != nil {
		return Image{}, describe(ref, err)
	}
	if len(m.Manifests) > 0 {
		first := ""
		for _, p := range m.Manifests {
			// "unknown" satırları imaj değil, derleme kanıtıdır.
			if p.Platform.OS != "linux" || slices.Contains(img.Archs, p.Platform.Arch) {
				continue
			}
			img.Archs = append(img.Archs, p.Platform.Arch)
			if first == "" || p.Platform.Arch == dockerArch(arch) {
				first = p.Digest
			}
		}
		if first == "" {
			return Image{}, describe(ref, errors.New("it has no Linux version"))
		}
		m = manifest{}
		if err := c.read(ctx, ref, "manifests/", first, &m); err != nil {
			return Image{}, describe(ref, err)
		}
	}
	var conf imageConfig
	if err := c.read(ctx, ref, "blobs/", m.Config.Digest, &conf); err != nil {
		return Image{}, describe(ref, err)
	}
	if len(img.Archs) == 0 {
		img.Archs = []string{conf.Arch}
	}
	img.User = conf.Config.User
	img.Ports = tcpPorts(conf.Config.ExposedPorts)
	for v := range conf.Config.Volumes {
		img.Volumes = append(img.Volumes, v)
	}
	slices.Sort(img.Archs)
	slices.Sort(img.Volumes)
	return img, nil
}

func tcpPorts(exposed map[string]struct{}) []uint32 {
	var out []uint32
	for p := range exposed {
		number, proto, _ := strings.Cut(p, "/")
		n, err := strconv.ParseUint(number, 10, 16)
		if err == nil && n > 0 && (proto == "" || proto == "tcp") {
			out = append(out, uint32(n))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func apiHost(ref imageref.Ref) string {
	if ref.IsDockerHub() {
		return hubHost
	}
	return ref.Host
}

// read, özetiyle adreslenen içeriği okur ve özetini DOĞRULAR: ayna ya da
// yönlendirilen sunucu başka bir şey verirse durur.
func (c *Client) read(ctx context.Context, ref imageref.Ref, kind, digest string, into any) error {
	if !imageref.ValidDigest(digest) {
		return errors.New("the registry sent something unexpected")
	}
	hosts := []string{apiHost(ref)}
	if ref.IsDockerHub() {
		hosts = []string{hubMirror, hubHost}
	}
	var err error
	for _, host := range hosts {
		if err = c.readFrom(ctx, host, ref.Path, kind+digest, digest, into); err == nil || ctx.Err() != nil {
			return err
		}
	}
	return err
}

func (c *Client) readFrom(ctx context.Context, host, path, what, digest string, into any) error {
	resp, err := c.fetch(ctx, http.MethodGet, host, path, what)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return errors.New("the registry's answer could not be read")
	}
	if sum := sha256.Sum256(body); "sha256:"+hex.EncodeToString(sum[:]) != digest {
		return errors.New("the registry's answer does not match its digest")
	}
	if err := json.Unmarshal(body, into); err != nil {
		return errors.New("the registry sent something unexpected")
	}
	return nil
}

// fetch, gerekirse adsız okuma jetonu alıp isteği yineler.
func (c *Client) fetch(ctx context.Context, method, host, path, what string) (*http.Response, error) {
	target := c.base(host) + "/v2/" + path + "/" + what
	resp, err := c.send(ctx, method, target, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		token, err := c.token(ctx, resp.Header.Get("WWW-Authenticate"), path)
		if err != nil {
			return nil, err
		}
		if resp, err = c.send(ctx, method, target, token); err != nil {
			return nil, err
		}
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusTooManyRequests:
		return nil, errors.New("the registry's download limit is reached, try again later")
	}
	return nil, fmt.Errorf("the registry answered %d", resp.StatusCode)
}

func (c *Client) send(ctx context.Context, method, target, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, errors.New("could not build the request")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "kadran")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the registry: %w", err)
	}
	return resp, nil
}

func (c *Client) token(ctx context.Context, challenge, path string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
		return "", ErrNotFound
	}
	parts := map[string]string{}
	for _, m := range challengePart.FindAllStringSubmatch(challenge, -1) {
		parts[m[1]] = m[2]
	}
	realm, err := url.Parse(parts["realm"])
	if err != nil || realm.Scheme != "https" || realm.Host == "" {
		return "", errors.New("the registry asked for a sign-in Kadran does not support")
	}
	q := realm.Query()
	q.Set("scope", "repository:"+path+":pull")
	if parts["service"] != "" {
		q.Set("service", parts["service"])
	}
	realm.RawQuery = q.Encode()
	resp, err := c.send(ctx, http.MethodGet, realm.String(), "")
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", ErrNotFound
	}
	var got struct {
		Token  string `json:"token"`
		Access string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&got); err != nil {
		return "", errors.New("the registry's sign-in answer could not be read")
	}
	if got.Token == "" {
		got.Token = got.Access
	}
	return got.Token, nil
}

func describe(ref imageref.Ref, err error) error {
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %s (private images are not supported: build them from a GitHub repository instead)", ErrNotFound, ref)
	}
	return fmt.Errorf("could not read the image %s: %w", ref, err)
}
