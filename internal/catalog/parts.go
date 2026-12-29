package catalog

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// Part, uygulamanın yanında çalışan servistir: MySQL, MongoDB, arama (K-194).
// Uygulama ona adıyla bağlanır ("mysql:3306").
type Part struct {
	Name string `json:"name"`
	// Title, kullanıcının gördüğü ad ("MariaDB").
	Title    string `json:"title"`
	Image    string `json:"image"`
	Pin      Pin    `json:"pin"`
	Port     uint32 `json:"port"`
	User     int    `json:"user"`
	Memory   uint64 `json:"memory"`
	Download uint64 `json:"download"`

	Volumes []Volume `json:"volumes,omitempty"`
	// Env değerlerinde {{AD}}, uygulamanın ürettiği parolanın yerini tutar.
	Env        map[string]string `json:"env,omitempty"`
	Dockerfile []string          `json:"dockerfile,omitempty"`
	Entrypoint []string          `json:"entrypoint,omitempty"`
	Command    []string          `json:"cmd,omitempty"`
}

// PartDockerfile, parçanın `catalog` dalındaki Dockerfile'ıdır.
func (a App) PartDockerfile(p Part) string { return a.ID + "/part-" + p.Name + ".Dockerfile" }

// TotalMemory, uygulamanın ve parçalarının bellek sınırı (MB).
func (a App) TotalMemory() uint64 {
	total := a.Memory
	for _, p := range a.Parts {
		total += p.Memory
	}
	return total
}

// TotalDownload, indirilecek imajların toplamı (MB).
func (a App) TotalDownload() uint64 {
	total := a.Download
	for _, p := range a.Parts {
		total += p.Download
	}
	return total
}

// StopFirst, güncellemede eski sürümün önce durup durmayacağıdır. Diski olan
// uygulamada iki sürüm aynı dosyaları birlikte yazardı.
func (a App) StopFirst() bool { return len(a.Volumes) > 0 }

// Settings, kurulumun ortam değişkenleridir; Parts, App.Parts ile aynı sırada.
type Settings struct {
	App   map[string]string
	Parts []map[string]string
}

// Settings, değişkenleri hazırlar. Parolalar her çağrıda yeniden üretilir;
// overrides'ta verilen parola üretilmez ve parçalara da o gider.
func (a App) Settings(domain string, overrides map[string]string) Settings {
	secrets := make(map[string]string, len(a.Secrets))
	pairs := []string{"{{url}}", "https://" + domain, "{{host}}", domain}
	for key, size := range a.Secrets {
		secret, given := overrides[key]
		if !given {
			raw := make([]byte, size)
			_, _ = rand.Read(raw) // Hata döndürmez; rastgele değer yoksa süreci düşürür.
			secret = hex.EncodeToString(raw)
			if key == a.Login.Secret {
				secret += loginSuffix
			}
		}
		secrets[key] = secret
		pairs = append(pairs, "{{"+key+"}}", secret)
	}
	fill := strings.NewReplacer(pairs...)
	filled := func(env map[string]string) map[string]string {
		out := make(map[string]string, len(env))
		for key, value := range env {
			out[key] = fill.Replace(value)
		}
		return out
	}

	s := Settings{App: filled(a.Env)}
	for key, value := range secrets {
		s.App[key] = value
	}
	for key, value := range overrides {
		s.App[key] = value
	}
	for _, p := range a.Parts {
		s.Parts = append(s.Parts, filled(p.Env))
	}
	return s
}

// AddressEnv, uygulamanın kendi adresini taşıyan değişkenleri verilen alan
// adıyla döner. Hiçbir tarif adresi parolayla aynı değişkende ya da bir
// parçada taşımaz (TestAddressStandsAlone).
func (a App) AddressEnv(domain string) map[string]string {
	fill := strings.NewReplacer("{{url}}", "https://"+domain, "{{host}}", domain)
	out := map[string]string{}
	for key, value := range a.Env {
		if filled := fill.Replace(value); filled != value {
			out[key] = filled
		}
	}
	return out
}
