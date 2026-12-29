package catalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Service, başka bir uygulamaya sonradan eklenebilen katalog parçasıdır.
type Service struct {
	Part
	About   Text              `json:"about"`
	Commit  string            `json:"commit"`
	Secrets map[string]int    `json:"secrets,omitempty"`
	Connect map[string]string `json:"connect"`
}

var loadServices = sync.OnceValue(func() []Service {
	entries, err := files.ReadDir("services")
	if err != nil {
		panic(err)
	}
	var out []Service
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		raw, err := files.ReadFile("services/" + entry.Name())
		if err != nil {
			panic(err)
		}
		var s Service
		if err := json.Unmarshal(raw, &s); err != nil {
			panic(fmt.Errorf("invalid service recipe %s: %w", id, err))
		}
		if id != s.Name {
			panic(fmt.Sprintf("service name %q does not match %s", s.Name, id))
		}
		out = append(out, s)
	}
	return out
})

func Services() []Service { return slices.Clone(loadServices()) }

func FindService(name string) (Service, bool) {
	for _, s := range loadServices() {
		if s.Name == name {
			return s, true
		}
	}
	return Service{}, false
}

// Recipe, ortak Dockerfile üreticisi ve kaynak denetimi için tek imajı tanımlar.
// Connect burada başlangıç betiğine girmez, ana uygulamaya yazılır.
func (s Service) Recipe() App {
	return App{ID: "services/" + s.Name, Name: s.Title, Commit: s.Commit, Image: s.Image, Pin: s.Pin,
		Port: s.Port, User: s.User, Memory: s.Memory, Download: s.Download, Volumes: s.Volumes,
		Entrypoint: s.Entrypoint, Command: s.Command, Dockerfile: s.Dockerfile}
}

// Settings yalnız Connect içindeki değişkenleri ana uygulamaya verir.
func (s Service) Settings(overrides map[string]string) Settings {
	a := App{Env: s.Connect, Secrets: s.Secrets, Parts: []Part{s.Part}}
	cfg := a.Settings("", overrides)
	for key := range cfg.App {
		if _, ok := s.Connect[key]; !ok {
			delete(cfg.App, key)
		}
	}
	return cfg
}
