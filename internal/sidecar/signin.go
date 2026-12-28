package sidecar

import (
	"context"
	"encoding/json"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// signInView, sunucunun oturum seçeneği (K-177): "ssh", "7d" ya da "8h".
type signInView struct {
	Policy string `json:"policy"`
	// Upgrade: sunucu 7 günü bilmiyor. TOTP kapalıyken anlaşılamaz (false);
	// orada CLI kurulumdan önce denetler.
	Upgrade bool `json:"upgrade"`
}

func (d *Dispatcher) dispatchSignIn(ctx context.Context, params json.RawMessage) (any, *Error) {
	return d.withConn(ctx, params, func(ctx context.Context, conn *client.Client) (any, error) {
		st, err := conn.RPC().GetTotpStatus(ctx, &kadranv1.GetTotpStatusRequest{})
		if err != nil {
			return nil, err
		}
		return signInOf(st), nil
	})
}

func signInOf(st *kadranv1.GetTotpStatusResponse) signInView {
	if !st.GetEnabled() {
		return signInView{Policy: "ssh"}
	}
	switch st.GetSessionPolicy() {
	case kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS:
		return signInView{Policy: "7d"}
	case kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS:
		return signInView{Policy: "8h"}
	default: // alanı bilmeyen eski sunucuda oturum 8 saat
		return signInView{Policy: "8h", Upgrade: true}
	}
}
