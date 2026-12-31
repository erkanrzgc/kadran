package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/confirm"
	"github.com/erkanrzgc/kadran/desktop/internal/guard"
	"github.com/erkanrzgc/kadran/internal/agents"
	"github.com/erkanrzgc/kadran/internal/toolrun"
)

// AgentState, Agents sayfasının bir sunucu için gösterdiği.
type AgentState struct {
	Permissions agents.Permissions `json:"permissions"`
	// Saved: izinler hiç kaydedilmediyse false. Tek komutluk bağlantı burada bir
	// şey yapamaz, eski hedefli bağlantı okuyabilir (K-222).
	Saved bool `json:"saved"`
	// Problem doluysa ("damaged", "newer", "unreadable") hiçbir şeye izin yoktur.
	Problem string         `json:"problem"`
	Entries []agents.Entry `json:"entries"`
}

func (b *Bridge) agentStore() (agents.Store, error) {
	if b.deps.Agents.Dir != "" {
		return b.deps.Agents, nil
	}
	return agents.Default()
}

func agentState(store agents.Store, target string) AgentState {
	p, saved, err := store.LoadSaved(target)
	state := AgentState{Permissions: p, Saved: saved}
	switch {
	case errors.Is(err, agents.ErrDamaged):
		state.Problem = "damaged"
	case errors.Is(err, agents.ErrNewer):
		state.Problem = "newer"
	case err != nil:
		state.Problem = "unreadable"
	}
	state.Permissions.Apps = append([]string{}, state.Permissions.Apps...)
	if state.Entries, err = store.Recent(target); err != nil {
		state.Problem = "unreadable"
	}
	return state
}

// AgentState, yardımcının bu sunucudaki izinleri ve son işleri. Yalnız bu
// bilgisayardaki dosyalar okunur.
func (b *Bridge) AgentState(target string) (AgentState, error) {
	t, err := guard.Target(target)
	if err != nil {
		return AgentState{}, err
	}
	store, err := b.agentStore()
	if err != nil {
		return AgentState{}, errors.New("could not find the settings folder")
	}
	return agentState(store, t), nil
}

// widens, next'in now'da olmayan bir izin verip vermediği.
func widens(now, next agents.Permissions) bool {
	if next.Read && !now.Read || next.Backup && !now.Backup {
		return true
	}
	for _, app := range next.Apps {
		for _, action := range []agents.Action{agents.Deploy, agents.Rollback} {
			if next.Allows(action, app) == nil && now.Allows(action, app) != nil {
				return true
			}
		}
	}
	// Uygulama seçilmeden açılan izin de sorulur: sonraki seçim onu işler kılar.
	return next.Deploy && !now.Deploy || next.Rollback && !now.Rollback
}

// AgentPermissions, izinleri değiştirir. İzin genişliyorsa yerel onay ister:
// ele geçmiş bir arayüz yardımcıya sessizce yetki verememeli.
func (b *Bridge) AgentPermissions(target string, permissions json.RawMessage) (any, error) {
	t, err := guard.Target(target)
	if err != nil {
		return nil, err
	}
	var next agents.Permissions
	dec := json.NewDecoder(bytes.NewReader(permissions))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&next); err != nil || slices.ContainsFunc(next.Apps, func(app string) bool { _, err := guard.AppID(app); return err != nil }) {
		return nil, errors.New("invalid agent permissions")
	}
	release, err := b.enter(t, "$agents")
	if err != nil {
		return nil, err
	}
	defer release()
	store, err := b.agentStore()
	if err != nil {
		return nil, errors.New("could not find the settings folder")
	}
	now, _, _ := store.LoadSaved(t) // okunamayan dosyada izin yok sayılır: her izin sorulur
	if widens(now, next) && (!b.deps.Fixture || t != fixtureTarget) {
		ok, err := b.confirmBox(func(language confirm.Language) confirm.Box { return confirm.Agents(language, t, next) })
		if err != nil {
			return nil, err
		}
		if !ok {
			return Cancelled{Cancelled: true}, nil
		}
	}
	if err := store.Save(t, next); err != nil {
		if errors.Is(err, agents.ErrNewer) {
			return nil, err
		}
		b.warn(err.Error())
		return nil, errors.New("could not save the permissions on this computer")
	}
	return agentState(store, t), nil
}

// AgentCommand, yardımcının çalıştıracağı `kadran` komutunun bu bilgisayardaki hâli.
type AgentCommand struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
}

// AgentCommand, komutu PATH'te ve kurulumun dizininde arar, sürümünü sorar.
func (b *Bridge) AgentCommand() AgentCommand {
	find := b.deps.AgentCommand
	if find == nil {
		find = findCommand
	}
	return find()
}

var versionLine = regexp.MustCompile(`^kadran (\S{1,64})`)

// setupCommand, kurulumun koyduğu komut (K-212). Kurulumun açtığı uygulama Path'in
// kurulumdan önceki hâlini taşır ve komutu orada göremez.
func setupCommand(localAppData string) string {
	path := filepath.Join(localAppData, "Programs", "kadran", "kadran.exe")
	if info, err := os.Stat(path); !filepath.IsAbs(path) || err != nil || !info.Mode().IsRegular() { //nolint:gosec // G703: yol kullanıcının kendi LOCALAPPDATA dizinidir, dosyanın yalnız varlığına bakılır.
		return ""
	}
	return path
}

func findCommand() AgentCommand {
	path, err := toolrun.Find("kadran")
	if err != nil {
		if path = setupCommand(os.Getenv("LOCALAPPDATA")); path == "" {
			return AgentCommand{}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found := AgentCommand{Installed: true}
	if res := toolrun.Run(ctx, path, "version"); res.Err == nil {
		if m := versionLine.FindSubmatch(res.Out); m != nil {
			found.Version = string(m[1])
		}
	}
	return found
}
