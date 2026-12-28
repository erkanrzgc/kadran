package api

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/totp"
)

const (
	msgPolicyCode    = "changing the session policy needs a current code from your authenticator app or a recovery code"
	msgTOTPChanged   = "TOTP was changed from another connection: sign in again and retry"
	msgUnknownPolicy = "choose a session policy: eight hours or seven days"
)

func policyToProto(p totp.Policy) kadranv1.SessionPolicy {
	if p == totp.PolicySevenDays {
		return kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS
	}
	return kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS
}

func policyFromProto(p kadranv1.SessionPolicy) (totp.Policy, bool) {
	switch p {
	case kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS:
		return totp.PolicyEightHours, true
	case kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS:
		return totp.PolicySevenDays, true
	default:
		return "", false
	}
}

// SetSessionPolicy, oturumların süresini seçer (K-177). Oturum kapıda
// denetlendi; taze kod her iki yönde de isteniyor: çalınmış bir jeton ne
// süresini uzatabilsin ne de herkesin oturumunu düşürebilsin.
func (s *Server) SetSessionPolicy(
	ctx context.Context, req *kadranv1.SetSessionPolicyRequest,
) (*kadranv1.SetSessionPolicyResponse, error) {
	fp := callerFingerprint(ctx)
	if fp == "" {
		return nil, status.Error(codes.FailedPrecondition, msgNeedsKey)
	}
	policy, ok := policyFromProto(req.GetPolicy())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, msgUnknownPolicy)
	}
	st, err := s.readTOTP(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Enabled() {
		return nil, status.Error(codes.FailedPrecondition, msgNoTOTP)
	}
	now := s.now()
	p := newProof(req.GetCode(), req.GetRecoveryCode())
	if err := s.stepUp(ctx, "session.policy", msgPolicyCode, fp, st, p, now); err != nil {
		return nil, err
	}

	gen, opErr := s.store.SetSessionPolicy(ctx, st, policy)
	params := map[string]string{"policy": string(policy)}
	if err := s.completed(ctx, "session.policy", auditTOTPTarget, params, opErr); err != nil {
		if errors.Is(err, store.ErrTOTPChanged) {
			return nil, status.Error(codes.FailedPrecondition, msgTOTPChanged)
		}
		return nil, status.Error(codes.Internal, "could not change the session policy")
	}
	token, exp := s.issueToken(st.TokenKey, fp, gen, policy, now)
	return &kadranv1.SetSessionPolicyResponse{SessionToken: token, ExpiresAt: timestamppb.New(exp)}, nil
}
