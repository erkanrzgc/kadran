package deploy

import (
	"context"
	"time"

	"github.com/erkanrzgc/kadran/internal/execclient"
)

const (
	lastOutputLines   = 40
	lastOutputBytes   = 16 << 10
	lastOutputTimeout = 10 * time.Second
)

// GateError, adayın (sürümün ya da yan servisin) hazır olamadığını bildirir.
// Uygulama yayında olmadığı için `kadran logs` onu gösteremez; son satırları
// burada taşınır. Error() onları İÇERMEZ: hata metni denetim zincirine
// yazılıyor, uygulamanın çıktısı ise sır taşıyabilir.
type GateError struct {
	Err    error
	Output []byte
}

func (e GateError) Error() string { return e.Err.Error() }
func (e GateError) Unwrap() error { return e.Err }

type logReader interface {
	ContainerLogs(context.Context, execclient.LogOptions, execclient.LogSink) error
}

// lastOutput, konteynerin son satırlarını okur. Okunamaması dağıtımın asıl
// hatasını örtmemeli: eldeki kadarı döner.
func lastOutput(ctx context.Context, from any, appID, releaseID string, index uint32) []byte {
	logs, ok := from.(logReader)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lastOutputTimeout)
	defer cancel()
	var out []byte
	_ = logs.ContainerLogs(ctx, execclient.LogOptions{
		AppID: appID, ReleaseID: releaseID, Replica: index, TailLines: lastOutputLines,
	}, func(data []byte, _ bool) error {
		out = append(out, data...)
		return nil
	})
	return out[max(0, len(out)-lastOutputBytes):]
}
