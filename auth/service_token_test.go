package auth

import (
	"encoding/base64"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIssueServiceToken_RoundTrip(t *testing.T) {
	t.Parallel()
	s := testService("service-secret")

	const ttl = 30 * 24 * time.Hour
	token, err := s.IssueServiceToken("service:risk", "service", ttl)
	require.NoError(t, err)
	require.NotEmpty(t, token)

	claims, err := s.Parse(token)
	require.NoError(t, err)
	assert.Equal(t, KindAccess, claims.Kind, "service tokens must be access tokens")
	assert.Equal(t, "service", claims.Role, "role is the caller-supplied string, not an enum")
	assert.Equal(t, "service:risk", claims.Subject)
	assert.Equal(t, "service:risk", claims.Username, "username mirrors the subject so audit consumers get a non-empty actor")
	assert.Equal(t, "tellurion", claims.Issuer)
	require.NotNil(t, claims.ExpiresAt)
	require.NotNil(t, claims.IssuedAt)
	assert.Equal(t, ttl, claims.ExpiresAt.Sub(claims.IssuedAt.Time),
		"the explicit ttl, not Config.AccessTokenTTL, must drive expiry")

	// No refresh half: the same token must be rejected by ParseRefresh.
	_, err = s.ParseRefresh(token)
	assert.ErrorIs(t, err, ErrInvalidToken, "service tokens are access-only; no refresh token is minted")
}

func TestIssueServiceToken_Expires(t *testing.T) {
	t.Parallel()
	s := testService("service-secret")

	token, err := s.IssueServiceToken("service:data", "service", time.Millisecond)
	require.NoError(t, err)

	time.Sleep(20 * time.Millisecond)

	_, err = s.Parse(token)
	assert.ErrorIs(t, err, ErrInvalidToken, "an expired service token must fail Parse")
}

func TestIssueServiceToken_RejectsBadParams(t *testing.T) {
	t.Parallel()
	s := testService("service-secret")

	cases := []struct {
		name    string
		subject string
		role    string
		ttl     time.Duration
	}{
		{"empty subject", "", "service", time.Hour},
		{"whitespace subject", "   ", "service", time.Hour},
		{"empty role", "service:risk", "", time.Hour},
		{"whitespace role", "service:risk", "\t", time.Hour},
		{"zero ttl", "service:risk", "service", 0},
		{"negative ttl", "service:risk", "service", -time.Minute},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := s.IssueServiceToken(tc.subject, tc.role, tc.ttl)
			assert.ErrorIs(t, err, ErrInvalidServiceToken)
		})
	}
}

func TestIssueServiceToken_DisabledService(t *testing.T) {
	t.Parallel()
	s := NewTokenService(Config{}) // no secret

	_, err := s.IssueServiceToken("service:risk", "service", time.Hour)
	assert.ErrorIs(t, err, ErrTokensDisabled)
}

// TestServiceToken is the acceptance test for I-V02.P1（双身份双权限）.
//
// 口径（design §1 V-02 / §3 E-V02-1）：服务令牌必须携带**显式 capability 声明**，
// 声明取自白名单枚举；无声明 / 声明为空 / 声明不在白名单 一律**拒绝**（fail-closed）。
// 这是设计要求的一次破坏性收紧：老令牌（V-02 之前签发、不带 capabilities claim）
// 从此不可用 —— 用例显式钉住这条失败，并钉住失败文案可读（要能定位到 subject 与 claim）。
//
// 既有行为（签名、过期、kind 判别）必须逐条不变，所以最后三条是那些不变量。
func TestServiceToken(t *testing.T) {
	t.Parallel()

	t.Run("no capability declaration is rejected (fail-closed)", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		// 老形态：V-02 之前的签发路径不带 capability 声明。
		legacy, err := s.IssueServiceToken("service:analysis", ServiceRole, time.Hour)
		require.NoError(t, err, "legacy issuance still mints a token; the tightening is at verification")
		assert.NotContains(t, jwtPayload(t, legacy), "capabilities",
			"legacy tokens must carry no capabilities claim, otherwise this test proves nothing")

		claims, err := s.ParseServiceToken(legacy)
		require.Error(t, err, "a service token without a capability declaration must fail closed")
		assert.ErrorIs(t, err, ErrMissingCapabilities)
		assert.Nil(t, claims)
		assert.Contains(t, err.Error(), "service:analysis", "the failure must name the subject for audit")
		assert.Contains(t, err.Error(), "capability", "the failure must name the missing claim")
	})

	t.Run("empty capability declaration is rejected", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		// 声明字段存在但是空集合：与「没有声明」等价，必须同样拒绝。
		empty, err := s.mint(Claims{
			Username:         "service:risk",
			Role:             ServiceRole,
			Kind:             KindAccess,
			Capabilities:     []Capability{},
			RegisteredClaims: jwtRegisteredClaims("service:risk", "tellurion"),
		})
		require.NoError(t, err)

		_, err = s.ParseServiceToken(empty)
		assert.ErrorIs(t, err, ErrMissingCapabilities, "an empty capability list must be rejected, not treated as unrestricted")

		// subject claim 缺失时也要报出可审计的 actor（回落到 username），
		// 否则日志里只剩「某条令牌无能力」，无法定位是谁。
		anonymousSubject, err := s.mint(Claims{
			Username:         "service:ghost",
			Role:             ServiceRole,
			Kind:             KindAccess,
			RegisteredClaims: jwtRegisteredClaims("", "tellurion"),
		})
		require.NoError(t, err)
		_, err = s.ParseServiceToken(anonymousSubject)
		assert.ErrorIs(t, err, ErrMissingCapabilities)
		assert.Contains(t, err.Error(), "service:ghost", "the failure must fall back to username when subject is empty")
	})

	t.Run("capability outside the whitelist is rejected at issuance", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		token, err := s.IssueServiceTokenWithCapabilities("service:analysis", ServiceRole, time.Hour,
			[]Capability{CapDataRead, "root:everything"})
		assert.ErrorIs(t, err, ErrUnknownCapability)
		assert.Empty(t, token, "no token may be minted from a non-whitelisted capability")
		assert.Contains(t, err.Error(), "root:everything", "the failure must name the offending capability")
	})

	t.Run("issuance requires at least one capability", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		for _, caps := range [][]Capability{nil, {}} {
			token, err := s.IssueServiceTokenWithCapabilities("service:analysis", ServiceRole, time.Hour, caps)
			assert.ErrorIs(t, err, ErrMissingCapabilities,
				"issuing a capability token without capabilities defeats the dual-identity split")
			assert.Empty(t, token)
		}
	})

	t.Run("capability outside the whitelist is rejected at verification", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		// 签名合法但 claim 越权（签发方被改过、或伪造者拿到了 secret）：必须拒绝。
		token, err := s.mint(Claims{
			Username:         "service:analysis",
			Role:             ServiceRole,
			Kind:             KindAccess,
			Capabilities:     []Capability{CapDataRead, "run:everything"},
			RegisteredClaims: jwtRegisteredClaims("service:analysis", "tellurion"),
		})
		require.NoError(t, err)

		_, err = s.ParseServiceToken(token)
		assert.ErrorIs(t, err, ErrUnknownCapability)
		assert.Contains(t, err.Error(), "run:everything")
	})

	t.Run("whitelisted capabilities pass", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		token, err := s.IssueServiceTokenWithCapabilities("service:risk", ServiceRole, 30*24*time.Hour,
			[]Capability{CapRunExecute, CapDataRead})
		require.NoError(t, err)

		// 线形状：capabilities 是显式 JSON 数组，不是散落的布尔开关。
		assert.Contains(t, jwtPayload(t, token), `"capabilities":["run:execute","data:read"]`,
			"the declaration must be an explicit capabilities claim (V-02.P1 wire shape)")

		claims, err := s.ParseServiceToken(token)
		require.NoError(t, err)
		assert.Equal(t, []Capability{CapRunExecute, CapDataRead}, claims.Capabilities)
		assert.Equal(t, "service:risk", claims.Subject)
		assert.Equal(t, ServiceRole, claims.Role)
		assert.Equal(t, KindAccess, claims.Kind)
	})

	t.Run("every advertised capability is whitelisted and exact", func(t *testing.T) {
		t.Parallel()

		known := KnownCapabilities()
		require.NotEmpty(t, known, "an empty whitelist would make every declaration invalid")
		sorted := append([]Capability(nil), known...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		assert.Equal(t, sorted, known, "the whitelist is published in a stable order")

		for _, c := range known {
			assert.True(t, c.Valid(), "advertised capability %q must validate", c)
		}
		// 精确匹配：不让 "data:read " / "DATA:READ" 这类近似串混进来。
		for _, c := range []Capability{"data:read ", "DATA:READ", "", "data", "data:root"} {
			assert.False(t, c.Valid(), "%q must not be a valid capability", c)
		}
	})

	t.Run("signature and expiry behaviour is unchanged", func(t *testing.T) {
		t.Parallel()
		s := testService("service-secret")

		valid, err := s.IssueServiceTokenWithCapabilities("service:risk", ServiceRole, time.Hour,
			[]Capability{CapDataRead})
		require.NoError(t, err)

		parts := strings.Split(valid, ".")
		require.Len(t, parts, 3)
		tampered := parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2]))
		_, err = s.ParseServiceToken(tampered)
		assert.ErrorIs(t, err, ErrInvalidToken, "a bad signature must stay ErrInvalidToken")

		expired, err := s.IssueServiceTokenWithCapabilities("service:risk", ServiceRole, time.Millisecond,
			[]Capability{CapDataRead})
		require.NoError(t, err)
		time.Sleep(20 * time.Millisecond)
		_, err = s.ParseServiceToken(expired)
		assert.ErrorIs(t, err, ErrInvalidToken, "an expired capability token must stay ErrInvalidToken")

		// refresh 半边即使带合法能力声明也不得被当成服务 access token。
		refresh, err := s.mint(Claims{
			Username:         "service:risk",
			Role:             ServiceRole,
			Kind:             KindRefresh,
			Capabilities:     []Capability{CapDataRead},
			RegisteredClaims: jwtRegisteredClaims("service:risk", "tellurion"),
		})
		require.NoError(t, err)
		_, err = s.ParseServiceToken(refresh)
		assert.ErrorIs(t, err, ErrInvalidToken, "only access tokens may carry service capabilities")

		// 禁用态（无 secret）仍然一律失败。
		disabled := NewTokenService(Config{})
		_, err = disabled.ParseServiceToken(valid)
		assert.ErrorIs(t, err, ErrInvalidToken, "a disabled service must not validate anything")
	})
}

// jwtPayload 取出 JWT 的 payload 段原文，用于钉住 claim 的线形状。
func jwtPayload(t *testing.T, token string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3, "a JWT has three dot-separated segments")
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	return string(raw)
}

// jwtRegisteredClaims 造一组形状正常的注册 claims，让用例只变化被测的那一项。
func jwtRegisteredClaims(subject, issuer string) jwt.RegisteredClaims {
	now := time.Now().UTC()
	return jwt.RegisteredClaims{
		Subject:   subject,
		Issuer:    issuer,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
}
