//go:build windows && !smoke

package main

import (
	"errors"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/win"
)

// trayNotifier, Windows tarafını ilk bildirimde açar: hiç bildirim
// göndermeyen Kadran saatin yanına simge koymaz.
type trayNotifier struct {
	onClick func()

	mu     sync.Mutex
	tray   *win.Notifier
	closed bool
}

func newNotifier(onClick func()) notifier { return &trayNotifier{onClick: onClick} }

func (n *trayNotifier) Show(title, body string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return errors.New("the app is closing")
	}
	if n.tray == nil {
		tray, err := win.NewNotifier(n.onClick)
		if err != nil {
			return err
		}
		n.tray = tray
	}
	return n.tray.Show(title, body)
}

// Close, simgeyi kaldırır; kalsaydı Windows üstüne gelinene dek ölü simgeyi gösterirdi.
func (n *trayNotifier) Close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.closed = true
	if n.tray != nil {
		n.tray.Close()
		n.tray = nil
	}
}
