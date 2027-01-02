// 模块职责：仅用标准库实现的最小 HS256 JWT 签发（Sign）与校验（Parse），无第三方 JWT 依赖。
// 调用链路：handler.go 的 issueCookie → Sign；auth.Middleware（RequireAuth）、
// handler.go 的 Session、favorites.Status 等可选鉴权点 → Parse。密钥来自 cfg.JWTSecret。
// 关键不变量 / 安全边界：算法固定 HS256，解析时严格校验 header.alg（拒绝 alg=none 与算法替换攻击）；
// 签名比较用 hmac.Equal 常数时间比较（防时序侧信道）；先验签、后解析 payload（绝不消费未验签内容）；
// exp 必须存在且 now >= exp 即过期；空密钥直接拒签/拒验，防止配置缺失时签发可伪造令牌。

package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	CookieName      = "fc_token"
	DefaultTokenTTL = 7 * 24 * time.Hour
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrTokenExpired = errors.New("token expired")
)

type Claims struct {
	Sub string `json:"sub"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// Sign issues an HS256 JWT with standard library primitives only.
func Sign(secret []byte, userID string, ttl time.Duration, now time.Time) (string, error) {
	if len(secret) == 0 {
		return "", errors.New("empty jwt secret")
	}
	if strings.TrimSpace(userID) == "" {
		return "", errors.New("empty subject")
	}
	if ttl <= 0 {
		return "", errors.New("invalid ttl")
	}

	headerBytes, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", err
	}
	claims := Claims{
		Sub: userID,
		Iat: now.Unix(),
		Exp: now.Add(ttl).Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	// JWT 规范要求 base64url 且不带 '=' 填充，故用 RawURLEncoding；
	// 签名对象是"编码后的 header.payload"原文，与 Parse 侧口径完全一致。
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerBytes) + "." + enc.EncodeToString(payloadBytes)
	signature := signHS256(secret, signingInput)
	return signingInput + "." + enc.EncodeToString(signature), nil
}

// Parse validates an HS256 JWT and returns its claims.
func Parse(secret []byte, token string, now time.Time) (*Claims, error) {
	if len(secret) == 0 {
		return nil, ErrInvalidToken
	}
	// 步骤 1：结构校验——必须是三段且各段非空。
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil, ErrInvalidToken
	}

	// 步骤 2：算法白名单。只接受 header 声明 HS256，
	// 杜绝攻击者改 alg=none 绕过验签、或换非对称算法用公钥当 HMAC 密钥的经典攻击。
	dec := base64.RawURLEncoding
	headerBytes, err := dec.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "HS256" {
		return nil, ErrInvalidToken
	}

	// 步骤 3：先验签再解析 payload——签名对不上时连 claims 都不解码，
	// hmac.Equal 常数时间比较防止逐字节比较的时序侧信道。
	signature, err := dec.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}
	expected := signHS256(secret, parts[0]+"."+parts[1])
	if !hmac.Equal(signature, expected) {
		return nil, ErrInvalidToken
	}

	// 步骤 4：claims 完整性与有效期。sub 非空、exp 必须显式存在（exp=0 视为无效，
	// 不允许"永不过期"令牌）；now >= exp 即过期，返回可区分的 ErrTokenExpired。
	payloadBytes, err := dec.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, ErrInvalidToken
	}
	if strings.TrimSpace(claims.Sub) == "" || claims.Exp == 0 {
		return nil, ErrInvalidToken
	}
	if now.Unix() >= claims.Exp {
		return nil, ErrTokenExpired
	}
	return &claims, nil
}

func signHS256(secret []byte, signingInput string) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}
