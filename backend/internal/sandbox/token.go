package sandbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"time"
)

// SignArtifactToken issues a stateless HMAC-SHA256 token bound to the artifact
// id and an absolute expiry timestamp. The signing payload is "<artifactID>:<exp>".
func SignArtifactToken(secret, artifactID string, ttl time.Duration) (token string, exp int64) {
	exp = time.Now().Add(ttl).Unix()
	if secret == "" || artifactID == "" {
		return "", exp
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(artifactID + ":" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil)), exp
}

// VerifyArtifactToken validates token integrity, artifact binding and expiry.
// Empty arguments, expired timestamps and mismatched signatures all return false.
func VerifyArtifactToken(secret, artifactID, token string, exp int64, now time.Time) bool {
	if secret == "" || artifactID == "" || token == "" || exp <= 0 {
		return false
	}
	if now.Unix() >= exp {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(artifactID + ":" + strconv.FormatInt(exp, 10)))
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(token)) == 1
}
