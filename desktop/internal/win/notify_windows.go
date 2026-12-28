package win

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"time"
	utf16enc "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows bildirimi (K-179): bildirim alanındaki simgenin balonu. Windows 10
// ve 11 bunu olağan bildirim olarak gösterir. Wails'in bildirimleri yerine bu
// seçildi: kayıt defterine COM sınıfı yazmaz, metin XML'e girmez, Kadran
// kapanınca simgesi de gider.

var (
	procShellNotifyIcon       = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	procExtractIconEx         = windows.NewLazySystemDLL("shell32.dll").NewProc("ExtractIconExW")
	procRegisterClassEx       = user32.NewProc("RegisterClassExW")
	procCreateWindowEx        = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procDefWindowProc         = user32.NewProc("DefWindowProcW")
	procGetMessage            = user32.NewProc("GetMessageW")
	procDispatchMessage       = user32.NewProc("DispatchMessageW")
	procPostMessage           = user32.NewProc("PostMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	procLoadIcon              = user32.NewProc("LoadIconW")
)

const (
	nimAdd, nimModify, nimDelete, nimSetVersion = 0, 1, 2, 4

	nifMessage, nifIcon, nifTip, nifInfo, nifShowTip = 0x1, 0x2, 0x4, 0x10, 0x80

	notifyIconVersion4 = 4

	niifUser, niifLargeIcon = 0x4, 0x20

	wmClose, wmDestroy = 0x10, 0x2
	wmUser             = 0x400
	ninSelect          = wmUser
	ninKeySelect       = wmUser + 1
	ninBalloonShow     = wmUser + 2
	ninBalloonClick    = wmUser + 5
	wmTray             = 0x8000 + 1 // WM_APP + 1
)

// Windows'un sınırları (kapanış sıfırı dahil).
const (
	maxInfoTitle = 64
	maxInfo      = 256
)

// shownWithin, Windows'un "gösterildi" iletisi (NIN_BALLOONSHOW) için beklenen
// süre. 28 Aralık 2026'da ölçüldü: Windows 11'de, ekran kilitliyken ~8 ms.
const shownWithin = 2 * time.Second

// ErrNotShown: Windows bildirimi aldı ama "gösterildi" iletisi gelmedi.
var ErrNotShown = errors.New("windows took the notification but did not confirm showing it; check Do not disturb and the notification settings of Windows")

type notifyIconData struct {
	Size            uint32
	Wnd             windows.HWND
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            windows.Handle
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [maxInfo]uint16
	Version         uint32
	InfoTitle       [maxInfoTitle]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     windows.Handle
}

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background windows.Handle
	MenuName, ClassName                *uint16
	IconSm                             windows.Handle
}

type winMsg struct {
	Wnd     windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

// Notifier, bildirim alanındaki simge. Simge ilk bildirimde eklenir, Close'da
// kalkar. Show ve Close aynı anda çağrılmaz; sırayı çağıran sağlar.
type Notifier struct {
	onClick func()
	// Pencere kendi iş parçacığında yaşar; mesajları orada okunur.
	hwnd        windows.HWND
	icon, large windows.Handle
	taskbar     uint32
	shown       chan struct{}
	done        chan struct{}

	// added, pencerenin iş parçacığından da değişir (Explorer yeniden başlayınca).
	added atomic.Bool
}

// NewNotifier, görünmeyen pencereyi açar; onClick, bildirime ya da simgeye basılınca koşar.
func NewNotifier(onClick func()) (*Notifier, error) {
	n := &Notifier{onClick: onClick, shown: make(chan struct{}, 1), done: make(chan struct{})}
	ready := make(chan error, 1)
	go n.run(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return n, nil
}

func (n *Notifier) run(ready chan<- error) {
	runtime.LockOSThread()
	defer close(n.done)
	if err := n.open(); err != nil {
		ready <- err
		return
	}
	ready <- nil
	var m winMsg
	for {
		// 0: WM_QUIT; -1: hata.
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { //nolint:gosec // GetMessage BOOL döner; -1 hata
			return
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m))) //nolint:errcheck
	}
}

func (n *Notifier) open() error {
	class, err := windows.UTF16PtrFromString(fmt.Sprintf("KadranNotifier%p", n))
	if err != nil {
		return err
	}
	created, err := windows.UTF16PtrFromString("TaskbarCreated")
	if err != nil {
		return err
	}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return fmt.Errorf("GetModuleHandleEx: %w", err)
	}
	taskbar, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(created)))
	n.taskbar = uint32(taskbar) //nolint:gosec // ileti numarası UINT
	n.loadIcons()
	wc := wndClassEx{WndProc: windows.NewCallback(n.message), Instance: instance, ClassName: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassEx: %w", err)
	}
	// Yalnız-ileti penceresi değil: görev çubuğu yeniden başlayınca gelen
	// "TaskbarCreated" yalnız üst düzey pencerelere yayınlanır.
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowEx: %w", err)
	}
	n.hwnd = windows.HWND(hwnd)
	return nil
}

func (n *Notifier) loadIcons() {
	if exe, err := os.Executable(); err == nil {
		if path, err := windows.UTF16PtrFromString(exe); err == nil {
			procExtractIconEx.Call(uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&n.large)), uintptr(unsafe.Pointer(&n.icon)), 1) //nolint:errcheck
		}
	}
	if n.icon == 0 {
		const idiApplication = 32512
		icon, _, _ := procLoadIcon.Call(0, idiApplication)
		n.icon, n.large = windows.Handle(icon), windows.Handle(icon)
	}
}

func (n *Notifier) message(hwnd windows.HWND, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case wmTray:
		switch l & 0xffff { // sürüm 4: olay alt sözcükte
		case ninBalloonShow:
			select {
			case n.shown <- struct{}{}:
			default:
			}
		case ninBalloonClick, ninSelect, ninKeySelect:
			go n.onClick()
		}
		return 0
	case wmClose:
		n.remove()
		procDestroyWindow.Call(uintptr(hwnd)) //nolint:errcheck
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0) //nolint:errcheck
		return 0
	case n.taskbar:
		// Explorer yeniden başladı: simge onunla gitti, sonraki bildirim ekler.
		n.added.Store(false)
	}
	r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(msg), w, l)
	return r
}

func (n *Notifier) data(flags uint32) notifyIconData {
	d := notifyIconData{Wnd: n.hwnd, ID: 1, Flags: flags, CallbackMessage: wmTray, Icon: n.icon, Version: notifyIconVersion4}
	d.Size = uint32(unsafe.Sizeof(d))
	copyText(d.Tip[:], "Kadran")
	return d
}

func shellNotify(action uintptr, d *notifyIconData) error {
	if r, _, _ := procShellNotifyIcon.Call(action, uintptr(unsafe.Pointer(d))); r == 0 {
		return errors.New("windows did not accept the notification")
	}
	return nil
}

func (n *Notifier) add() error {
	if n.added.Load() {
		return nil
	}
	d := n.data(nifMessage | nifIcon | nifTip | nifShowTip)
	if err := shellNotify(nimAdd, &d); err != nil {
		return err
	}
	n.added.Store(true)
	return shellNotify(nimSetVersion, &d)
}

func (n *Notifier) remove() {
	if n.added.Swap(false) {
		d := n.data(0)
		_ = shellNotify(nimDelete, &d)
	}
}

// Show, bildirimi gösterir ve Windows'un "gösterildi" iletisini bekler;
// gelmezse ErrNotShown döner.
func (n *Notifier) Show(title, body string) error {
	if err := n.add(); err != nil {
		return err
	}
	select {
	case <-n.shown:
	default:
	}
	d := n.data(nifInfo)
	copyText(d.InfoTitle[:], title)
	copyText(d.Info[:], body)
	d.InfoFlags, d.BalloonIcon = niifUser|niifLargeIcon, n.large
	if err := shellNotify(nimModify, &d); err != nil {
		return err
	}
	select {
	case <-n.shown:
		return nil
	case <-time.After(shownWithin):
		return ErrNotShown
	}
}

// Close, simgeyi kaldırır ve pencereyi kapatır. İleti kuyruğu doluysa bir süre
// yeniden dener; pencere yine de kapanmazsa Kadran'ın kapanışını tutmaz.
func (n *Notifier) Close() {
	deadline := time.After(shownWithin)
	for {
		posted, _, _ := procPostMessage.Call(uintptr(n.hwnd), wmClose, 0, 0)
		retry := time.After(50 * time.Millisecond)
		if posted != 0 {
			retry = nil
		}
		select {
		case <-n.done:
			return
		case <-deadline:
			return
		case <-retry:
		}
	}
}

// copyText, metni sığdığı kadar yazar; son yer kapanış sıfırıdır ve bir
// yedek çift (emoji) ortadan bölünmez.
func copyText(dst []uint16, text string) {
	units := utf16enc.Encode([]rune(text))
	if room := len(dst) - 1; len(units) > room {
		units = units[:room]
		if last := units[room-1]; last >= 0xd800 && last < 0xdc00 {
			units = units[:room-1]
		}
	}
	copy(dst, units)
}
