package client

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Taze kod (K-177) ──────────────────────────────────────────────────
//
// Hangi işlemin kod istediğini istemci bilmez, sunucu söyler: çağrı "fresh
// code needed" ile dönerse (sunucu o hatayı işlemi başlatmadan verir) kod
// sorulur ve çağrı bir kez yinelenir.
//
// Soran, bağlantıda değil bağlamda taşınır: masaüstü konsolu bağlantıyı
// komutlar arasında paylaşıyor, kod ve soran bir sonrakine sızmamalı.

// Proof, taze kanıttır; ikisinden yalnız biri dolu olur.
type Proof struct {
	Code     string
	Recovery string
}

type freshCodeKey struct{}

type freshCodeAsker struct {
	base context.Context // komutun süresiz bağlamı
	ask  func(context.Context) (Proof, error)
}

// WithFreshCode, bu bağlamla yapılan çağrılarda sunucu taze kod isterse ask'ın
// çağrılmasını sağlar. ctx süresiz olmalı: ikinci deneme ona dayanır, yani
// kodun yazılması komutun süresinden yemez. ask nil ise sorma kapanır.
func WithFreshCode(ctx context.Context, ask func(context.Context) (Proof, error)) context.Context {
	return context.WithValue(ctx, freshCodeKey{}, freshCodeAsker{base: ctx, ask: ask})
}

// retryContext, err taze kod istiyorsa kodu sorar ve ikinci denemenin
// bağlamını döner. ok false ise yinelenmez, dönen hata geçerlidir.
func (c *Client) retryContext(ctx context.Context, err error) (_ context.Context, _ context.CancelFunc, ok bool, _ error) {
	asker, _ := ctx.Value(freshCodeKey{}).(freshCodeAsker)
	if asker.ask == nil || !IsFreshCodeError(err) {
		return nil, nil, false, err
	}
	deadline, limited := ctx.Deadline()
	left := time.Until(deadline)
	p, err := asker.ask(asker.base)
	if err != nil {
		return nil, nil, false, err
	}
	key, value := totp.CodeMetadataKey, p.Code
	if p.Recovery != "" {
		key, value = totp.RecoveryMetadataKey, p.Recovery
	}
	// Süre dolması beklenir (kod yazılırken geçti); çağıranın VAZGEÇMESİ değil.
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, nil, false, status.FromContextError(ctx.Err()).Err()
	}
	next, cancel := context.WithCancel(asker.base)
	if limited {
		cancel()
		next, cancel = context.WithTimeout(asker.base, left)
	}
	stop := context.AfterFunc(ctx, func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			cancel()
		}
	})
	done := func() { stop(); cancel() }
	return metadata.AppendToOutgoingContext(c.withSession(next), key, value), done, true, nil
}

// freshStream, ilk okumada taze kod istenirse akışı kodla yeniden açar:
// akışlarda sunucunun reddi açılışta değil ilk okumada gelir.
type freshStream struct {
	grpc.ClientStream
	c        *Client
	ctx      context.Context
	open     func(context.Context) (grpc.ClientStream, error)
	request  any
	received bool
	cancel   context.CancelFunc // ikinci akışın bağlamı; açılmadıysa nil
}

func (s *freshStream) SendMsg(m any) error {
	s.request = m
	return s.ClientStream.SendMsg(m)
}

func (s *freshStream) RecvMsg(m any) error {
	err := s.ClientStream.RecvMsg(m)
	if err != nil && !s.received && s.cancel == nil {
		err = s.reopen(m, err)
	}
	if err != nil && s.cancel != nil {
		s.cancel()
	}
	s.received = true
	return err
}

func (s *freshStream) reopen(m any, cause error) error {
	ctx, cancel, ok, err := s.c.retryContext(s.ctx, cause)
	if !ok {
		return err
	}
	s.cancel = cancel
	next, err := s.open(ctx)
	if err != nil {
		return err
	}
	s.ClientStream = next
	if err := next.SendMsg(s.request); err != nil {
		return err
	}
	if err := next.CloseSend(); err != nil {
		return err
	}
	return next.RecvMsg(m)
}
