package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

const (
	manifestTypes = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
		"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
	maxAnswer = 8 << 20
	megabyte  = 1 << 20
)

var (
	errGone     = errors.New("the image is not in the registry any more")
	digestShape = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	authParam   = regexp.MustCompile(`(\w+)="([^"]*)"`)
	// Kadran'ın çalıştığı işlemciler; ilki denemenin ve boyutun ölçüldüğüdür.
	processors = []string{"amd64", "arm64"}
)

// registry, imaj kayıt depolarına kimliksiz sorar. HEAD, Docker Hub'ın indirme
// sınırından düşmez; bu yüzden değişiklik önce HEAD ile aranır.
type registry struct {
	client *http.Client
	// scheme yalnız testte "http"dir.
	scheme string
}

func newRegistry() *registry {
	return &registry{client: &http.Client{Timeout: 30 * time.Second}, scheme: "https"}
}

// reference, "depo:etiket" adının parçaları.
type reference struct{ host, repository, tag string }

func parseReference(image string) (reference, error) {
	cut := strings.LastIndex(image, ":")
	if cut < 0 || strings.Contains(image[cut:], "/") {
		return reference{}, fmt.Errorf("%q has no tag", image)
	}
	name, tag := image[:cut], image[cut+1:]
	host, rest, found := strings.Cut(name, "/")
	switch {
	case !found:
		return reference{"registry-1.docker.io", "library/" + name, tag}, nil
	case !strings.ContainsAny(host, ".:"):
		return reference{"registry-1.docker.io", name, tag}, nil
	case host == "docker.io":
		return parseReference(rest + ":" + tag)
	}
	return reference{host, rest, tag}, nil
}

func (r *registry) ask(ctx context.Context, method string, ref reference, path string) (*http.Response, error) {
	address := fmt.Sprintf("%s://%s/v2/%s/%s", r.scheme, ref.host, ref.repository, path)
	resp, err := r.send(ctx, method, address, "")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		return resp, err
	}
	_ = resp.Body.Close()
	token, err := r.token(ctx, resp.Header.Get("WWW-Authenticate"), ref.repository)
	if err != nil {
		return nil, err
	}
	return r.send(ctx, method, address, token)
}

func (r *registry) send(ctx context.Context, method, address, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", manifestTypes)
	req.Header.Set("User-Agent", "kadran-catalog")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return r.client.Do(req) //nolint:gosec // adresler deponun kendi tariflerinden
}

// token, herkese açık depoyu okuma izni ister; parola gönderilmez.
func (r *registry) token(ctx context.Context, challenge, repository string) (string, error) {
	params := map[string]string{}
	for _, m := range authParam.FindAllStringSubmatch(challenge, -1) {
		params[m[1]] = m[2]
	}
	if params["realm"] == "" {
		return "", errors.New("the registry asks for a password")
	}
	query := url.Values{"scope": {"repository:" + repository + ":pull"}}
	if params["service"] != "" {
		query.Set("service", params["service"])
	}
	resp, err := r.send(ctx, http.MethodGet, params["realm"]+"?"+query.Encode(), "") //nolint:bodyclose // decode kapatır
	if err != nil {
		return "", err
	}
	var answer struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := decode(resp, &answer); err != nil {
		return "", fmt.Errorf("could not get a read token: %w", err)
	}
	if answer.Token == "" {
		answer.Token = answer.AccessToken
	}
	return answer.Token, nil
}

func decode(resp *http.Response, into any) error {
	defer func() { _ = resp.Body.Close() }()
	if err := answered(resp); err != nil {
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(into)
}

func answered(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errGone
	}
	return fmt.Errorf("the registry answered %s", resp.Status)
}

// digest, etiketin (ya da özetin) bugünkü özetini indirmeden okur.
func (r *registry) digest(ctx context.Context, image, tagOrDigest string) (string, error) {
	ref, err := parseReference(image)
	if err != nil {
		return "", err
	}
	if tagOrDigest == "" {
		tagOrDigest = ref.tag
	}
	resp, err := r.ask(ctx, http.MethodHead, ref, "manifests/"+tagOrDigest)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	if err := answered(resp); err != nil {
		return "", err
	}
	digest := resp.Header.Get("Docker-Content-Digest")
	if !digestShape.MatchString(digest) {
		return "", errors.New("the registry gave no digest")
	}
	return digest, nil
}

type manifest struct {
	Manifests []struct {
		Digest   string `json:"digest"`
		Platform struct {
			Architecture string `json:"architecture"`
			OS           string `json:"os"`
		} `json:"platform"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Layers []struct {
		Size uint64 `json:"size"`
	} `json:"layers"`
}

// facts, bir özetin tarifte duran bilgileri. size, sıkıştırılmış katmanların
// boyutudur (MB); env, imajın kendi ortam değişkenleri.
type facts struct {
	pin  catalog.Pin
	size uint64
	env  []string
}

// inspect, özetin bilgilerini imajı indirmeden okur.
func (r *registry) inspect(ctx context.Context, image, digest string) (facts, error) {
	pin := catalog.Pin{Digest: digest}
	ref, err := parseReference(image)
	if err != nil {
		return facts{}, err
	}
	fetch := func(path string, into any) error {
		resp, err := r.ask(ctx, http.MethodGet, ref, path) //nolint:bodyclose // decode kapatır
		if err != nil {
			return err
		}
		return decode(resp, into)
	}
	var index, m manifest
	if err := fetch("manifests/"+digest, &index); err != nil {
		return facts{}, err
	}
	m = index
	if len(index.Manifests) > 0 {
		perProcessor := map[string]string{}
		for _, entry := range index.Manifests {
			if _, seen := perProcessor[entry.Platform.Architecture]; !seen && entry.Platform.OS == "linux" {
				perProcessor[entry.Platform.Architecture] = entry.Digest
			}
		}
		for _, processor := range processors {
			if perProcessor[processor] != "" {
				pin.Arch = append(pin.Arch, processor)
			}
		}
		main, ok := perProcessor[processors[0]]
		if !ok {
			return facts{}, fmt.Errorf("the image has no %s version", processors[0])
		}
		m = manifest{}
		if err := fetch("manifests/"+main, &m); err != nil {
			return facts{}, err
		}
	}
	var config struct {
		Architecture string `json:"architecture"`
		Config       struct {
			Entrypoint []string          `json:"Entrypoint"`
			Cmd        []string          `json:"Cmd"`
			Env        []string          `json:"Env"`
			Labels     map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := fetch("blobs/"+m.Config.Digest, &config); err != nil {
		return facts{}, err
	}
	if len(pin.Arch) == 0 {
		pin.Arch = []string{config.Architecture}
	}
	// Tarifte boş komut null değil boş listedir.
	pin.Entrypoint, pin.Cmd = append([]string{}, config.Config.Entrypoint...), append([]string{}, config.Config.Cmd...)
	pin.Version = config.Config.Labels["org.opencontainers.image.version"]
	var size uint64
	for _, layer := range m.Layers {
		size += layer.Size
	}
	return facts{pin, max(1, (size+megabyte/2)/megabyte), config.Config.Env}, nil
}
