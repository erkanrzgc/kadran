// Package imageref, kullanıcının verdiği imaj adını çözer ve kadran-git'in
// derlemeye verdiği Dockerfile'ı üretir (K-200).
package imageref

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Owner, imajdan kurulan uygulamaların kaynak sahibi. GitHub adında nokta
// olamadığı için gerçek bir hesapla karışmaz.
const Owner = "kadran.image"

const (
	dockerHub     = "docker.io"
	maxNameLen    = 255
	commitHexLen  = 40
	defaultTag    = "latest"
	digestPrefix  = "sha256:"
	maxUserNumber = 1 << 31
)

// Desenlerde boşluk, satır sonu, $ ve tırnak yok: ad Dockerfile'a yazılıyor.
var (
	hostPattern   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*\.[a-z][a-z0-9-]*[a-z0-9](:[0-9]{1,5})?$`)
	pathPattern   = regexp.MustCompile(`^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*$`)
	tagPattern    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	userPattern   = regexp.MustCompile(`^[1-9][0-9]{0,9}(:[0-9]{1,10})?$`)
)

// Ref, bir imaj adının parçaları.
type Ref struct{ Host, Path, Tag, Digest string }

// Parse, "nginx", "ghcr.io/ben/web:1.2" ya da "…@sha256:…" biçimini çözer.
func Parse(s string) (Ref, error) {
	bad := func(why string) (Ref, error) {
		return Ref{}, fmt.Errorf("invalid image: %s — write it like ghcr.io/owner/app:1.2", why)
	}
	if s == "" || len(s) > maxNameLen {
		return bad("empty or too long")
	}
	name, digest, pinned := strings.Cut(s, "@")
	if pinned && !digestPattern.MatchString(digest) {
		if strings.Contains(digest, "/") || strings.Contains(name, ":") && !strings.HasPrefix(digest, "sha256:") {
			return Ref{}, errors.New("invalid image: registry credentials are not supported")
		}
		return bad("the digest must be sha256: and 64 hex digits")
	}
	host, path, found := strings.Cut(name, "/")
	if !found || !strings.ContainsAny(host, ".:") && host != "localhost" {
		host, path = dockerHub, name
	}
	path, tag, tagged := strings.Cut(path, ":")
	if tagged && !tagPattern.MatchString(tag) {
		return bad("the tag is not valid")
	}
	if !tagged && !pinned {
		tag = defaultTag
	}
	switch host {
	case "index.docker.io", "registry-1.docker.io", "hub.docker.com":
		host = dockerHub
	}
	if !hostPattern.MatchString(host) {
		return bad("the registry must be a domain name")
	}
	if host == dockerHub && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	if !pathPattern.MatchString(path) {
		return bad("the name may only have lowercase letters, digits, and . _ - between them")
	}
	return Ref{Host: host, Path: path, Tag: tag, Digest: digest}, nil
}

// Name, etiketsiz tam ad.
func (r Ref) Name() string { return r.Host + "/" + r.Path }

func (r Ref) String() string {
	out := r.Name()
	if r.Tag != "" {
		out += ":" + r.Tag
	}
	if r.Digest != "" {
		out += "@" + r.Digest
	}
	return out
}

// IsDockerHub, adın Docker Hub'da olduğunu söyler.
func (r Ref) IsDockerHub() bool { return r.Host == dockerHub }

// ValidDigest, "sha256:" ve 64 küçük onaltılık hane ister.
func ValidDigest(d string) bool { return digestPattern.MatchString(d) }

// ValidUser, "1000" ya da "1000:1000" ister. Root (0) kabul edilmez.
func ValidUser(u string) bool {
	if !userPattern.MatchString(u) {
		return false
	}
	for _, part := range strings.Split(u, ":") {
		n := 0
		for _, c := range part {
			n = n*10 + int(c-'0')
		}
		if n >= maxUserNumber {
			return false
		}
	}
	return true
}

// Source, derlenecek tek imaj sürümü.
type Source struct{ Name, Digest, User string }

// Dockerfile, sürümün tamamını anlatan Dockerfile. Yalnız denetlenmiş
// alanlardan kurulur; User boşsa imajın kendi kullanıcısı kalır.
func (s Source) Dockerfile() (string, error) {
	ref, err := Parse(s.Name)
	if err != nil {
		return "", err
	}
	if ref.Name() != s.Name {
		return "", fmt.Errorf("image name is not in full form (%q, expected %q)", s.Name, ref.Name())
	}
	if !ValidDigest(s.Digest) {
		return "", errors.New("the image digest must be sha256: and 64 hex digits")
	}
	out := "FROM " + s.Name + "@" + s.Digest + "\n"
	if s.User != "" {
		if !ValidUser(s.User) {
			return "", fmt.Errorf("invalid user (%q) — a number like 1000, not 0", s.User)
		}
		out += "USER " + s.User + "\n"
	}
	return out, nil
}

// Commit, sürümün kimliği: Dockerfile özetinin ilk 40 hanesi. Farklı imaj ya da
// kullanıcı farklı kimlik demek; geri alma bu yüzden doğru imajı bulur.
func (s Source) Commit() (string, error) {
	file, err := s.Dockerfile()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(file))
	return hex.EncodeToString(sum[:])[:commitHexLen], nil
}
