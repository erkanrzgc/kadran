package sidecar

import (
	"context"
	"encoding/json"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// gitlabStatus, GitLab bağlantısının durumu (K-215). Bağlama ve kesme burada
// yok: anahtar yalnız konsoldaki gizli istemden, yönetici bağlantısıyla gider.
func (d *Dispatcher) gitlabStatus(ctx context.Context, params json.RawMessage) (any, *Error) {
	if _, err := decodeGitHub("gitlab.status", params); err != nil {
		return nil, &Error{Code: CodeInvalidParams, Message: err.Error()}
	}
	return d.withConn(ctx, params, func(ctx context.Context, conn *client.Client) (any, error) {
		resp, err := conn.RPC().GetGitLabStatus(ctx, &kadranv1.GetGitLabStatusRequest{})
		if err != nil {
			return nil, err
		}
		return ProtoToJSON(resp)
	})
}
