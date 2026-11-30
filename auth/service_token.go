package auth

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Capability 是服务令牌可以声明的权限粒度（I-V02.P1「双身份双权限」）。
//
// 为什么不用 role：角色是给人看的档位（viewer / trader / admin），是「谁」；
// capability 是「能做什么」，是控制面与执行面唯一的权限边界。一个服务账号可以
// 只拿 run:execute 而没有 data:write —— 角色字符串做不到这件事。
//
// 本包只定义**机制**：能力名是通用访问类别，具体「哪条路由要哪个能力」属于
// 各服务的路由策略（kit 不含业务概念，见 docs/SCOPE.md §2）。
type Capability string

const (
	// CapDataRead 读数据面（查询、导数据）。
	CapDataRead Capability = "data:read"
	// CapDataWrite 写数据面（落库、改资料）。
	CapDataWrite Capability = "data:write"
	// CapRunRead 读计算产物（运行结果、报告）。
	CapRunRead Capability = "run:read"
	// CapRunExecute 触发计算（跑批量、跑回测这类消耗资源的动作）。
	CapRunExecute Capability = "run:execute"
	// CapAuditWrite 写审计（跨面审计、越权留证）。
	CapAuditWrite Capability = "audit:write"
)

// capabilityWhitelist 是能力名的**闭集**。声明必须逐字命中，不做前缀/大小写模糊匹配：
// 白名单一旦模糊，"data:read" 与 "data:readonly" 就成了两条永不相交的权限，
// 判定只看字符串相等最不容易出歧义。
var capabilityWhitelist = map[Capability]struct{}{
	CapDataRead:   {},
	CapDataWrite:  {},
	CapRunRead:    {},
	CapRunExecute: {},
	CapAuditWrite: {},
}

// Valid reports whether c is a whitelisted capability. Empty string is not.
func (c Capability) Valid() bool {
	_, ok := capabilityWhitelist[c]
	return ok
}

// KnownCapabilities returns the whitelist in stable (sorted) order. Exported so
// a caller can render it in a 401/403 body and an operator can see what the
// issuer accepts — without this, the whitelist is only discoverable by failing.
func KnownCapabilities() []Capability {
	out := make([]Capability, 0, len(capabilityWhitelist))
	for c := range capabilityWhitelist {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// IssueServiceToken mints a long-lived access token for a service account.
//
// Unlike IssueTokens it is not tied to a user row: subject is caller-chosen
// (for example "service:risk"), role is an opaque caller-chosen string (for
// example "service"), and ttl is explicit. Only an access token is produced —
// there is no refresh half, so this token never goes through Refresh.
//
// Rotation and distribution belong to the caller (core QT-71): mint the token
// from an operator-controlled process, inject it through the deployment's
// secret mechanism, and rotate it on the caller's schedule. This package never
// stores tokens, keeps no revocation list, and knows no service registry.
//
// Empty (or whitespace-only) subject, empty (or whitespace-only) role, and
// non-positive ttl are rejected with ErrInvalidServiceToken. A disabled
// service (empty JWT secret) returns ErrTokensDisabled, like IssueTokens.
//
// Capability warning (I-V02.P1): this function mints a token with NO capability
// declaration — the pre-V-02 shape. ParseServiceToken rejects such a token
// (ErrMissingCapabilities) by design; it stays only so a caller that still uses
// the generic Parse path keeps compiling. New code must call
// IssueServiceTokenWithCapabilities.
func (s *TokenService) IssueServiceToken(subject, role string, ttl time.Duration) (string, error) {
	return s.issueServiceToken(subject, role, ttl, nil)
}

// IssueServiceTokenWithCapabilities mints a service token that declares exactly
// the capabilities it is meant to use.
//
// The declaration is mandatory and closed: an empty list is ErrMissingCapabilities
// and any non-whitelisted entry is ErrUnknownCapability — both at issuance, so a
// typo never reaches production as a live-but-useless (or silently over-privileged)
// credential.
func (s *TokenService) IssueServiceTokenWithCapabilities(subject, role string, ttl time.Duration, capabilities []Capability) (string, error) {
	if len(capabilities) == 0 {
		return "", fmt.Errorf("%w: issuing a service token for %q requires at least one capability from %v",
			ErrMissingCapabilities, subject, KnownCapabilities())
	}
	for _, c := range capabilities {
		if !c.Valid() {
			return "", fmt.Errorf("%w: %q (whitelist: %v)", ErrUnknownCapability, c, KnownCapabilities())
		}
	}
	return s.issueServiceToken(subject, role, ttl, capabilities)
}

func (s *TokenService) issueServiceToken(subject, role string, ttl time.Duration, capabilities []Capability) (string, error) {
	if !s.Enabled() {
		return "", ErrTokensDisabled
	}
	if strings.TrimSpace(subject) == "" {
		return "", fmt.Errorf("%w: subject must not be empty", ErrInvalidServiceToken)
	}
	if strings.TrimSpace(role) == "" {
		return "", fmt.Errorf("%w: role must not be empty", ErrInvalidServiceToken)
	}
	if ttl <= 0 {
		return "", fmt.Errorf("%w: ttl must be positive (got %s)", ErrInvalidServiceToken, ttl)
	}

	now := time.Now().UTC()
	claims := Claims{
		Username:     subject,
		Role:         role,
		Kind:         KindAccess,
		Capabilities: capabilities,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			Issuer:    s.cfg.Issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return s.mint(claims)
}

// ParseServiceToken validates a service token AND its capability declaration.
//
// Failure modes, all fail-closed:
//   - signature / expiry / disabled service → ErrInvalidToken (same as Parse);
//   - not an access token → ErrInvalidToken (a refresh half never grants caps);
//   - no capabilities claim, or an empty one → ErrMissingCapabilities;
//   - any capability outside the whitelist → ErrUnknownCapability.
//
// This is the verification path a service-to-service boundary must use. Calling
// Parse instead only proves "the token is authentic", not "it may do this".
func (s *TokenService) ParseServiceToken(token string) (*Claims, error) {
	claims, err := s.Parse(token)
	if err != nil {
		return nil, err
	}
	if claims.Kind != KindAccess {
		return nil, ErrInvalidToken
	}
	subject := claims.Subject
	if subject == "" {
		subject = claims.Username
	}
	if len(claims.Capabilities) == 0 {
		return nil, fmt.Errorf("%w: subject %q carries neither a capabilities claim nor a whitelisted entry; "+
			"tokens issued before V-02 must be re-issued with explicit capabilities", ErrMissingCapabilities, subject)
	}
	for _, c := range claims.Capabilities {
		if !c.Valid() {
			return nil, fmt.Errorf("%w: subject %q declares %q; allowed: %v",
				ErrUnknownCapability, subject, c, KnownCapabilities())
		}
	}
	return claims, nil
}
