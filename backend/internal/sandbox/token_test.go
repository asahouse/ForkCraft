package sandbox

import (
	"strings"
	"testing"
	"time"
)

const testSecret = "unit-test-sandbox-secret-0123456789"

func TestSignAndVerifyArtifactToken(t *testing.T) {
	const artifactID = "11111111-1111-4111-8111-111111111111"

	token, exp := SignArtifactToken(testSecret, artifactID, time.Hour)
	if token == "" {
		t.Fatal("expected non-empty token")
	}
	if exp <= time.Now().Unix() {
		t.Fatalf("exp = %d, want in the future", exp)
	}
	if !VerifyArtifactToken(testSecret, artifactID, token, exp, time.Now()) {
		t.Fatal("valid token rejected")
	}
}

func TestVerifyArtifactTokenExpired(t *testing.T) {
	const artifactID = "11111111-1111-4111-8111-111111111111"

	token, exp := SignArtifactToken(testSecret, artifactID, time.Hour)
	if VerifyArtifactToken(testSecret, artifactID, token, exp, time.Unix(exp, 0)) {
		t.Fatal("token at exact expiry must be rejected")
	}
	if VerifyArtifactToken(testSecret, artifactID, token, exp, time.Unix(exp+1, 0)) {
		t.Fatal("expired token must be rejected")
	}
	// A correctly signed token with a past exp is still expired.
	expiredToken, expiredExp := SignArtifactToken(testSecret, artifactID, -time.Minute)
	if VerifyArtifactToken(testSecret, artifactID, expiredToken, expiredExp, time.Now()) {
		t.Fatal("past-exp token must be rejected")
	}
}

func TestVerifyArtifactTokenTampered(t *testing.T) {
	const artifactID = "11111111-1111-4111-8111-111111111111"

	token, exp := SignArtifactToken(testSecret, artifactID, time.Hour)
	now := time.Now()

	// Tamper token.
	tampered := token[:len(token)-1] + flipHex(token[len(token)-1])
	if VerifyArtifactToken(testSecret, artifactID, tampered, exp, now) {
		t.Fatal("tampered token accepted")
	}

	// Tamper artifact id.
	if VerifyArtifactToken(testSecret, "22222222-2222-4222-8222-222222222222", token, exp, now) {
		t.Fatal("token accepted for another artifact id")
	}

	// Tamper exp.
	if VerifyArtifactToken(testSecret, artifactID, token, exp+3600, now) {
		t.Fatal("token accepted with tampered exp")
	}

	// Wrong secret.
	if VerifyArtifactToken("another-secret", artifactID, token, exp, now) {
		t.Fatal("token accepted with wrong secret")
	}
}

func TestVerifyArtifactTokenEmptyParams(t *testing.T) {
	const artifactID = "11111111-1111-4111-8111-111111111111"
	token, exp := SignArtifactToken(testSecret, artifactID, time.Hour)
	now := time.Now()

	if VerifyArtifactToken("", artifactID, token, exp, now) {
		t.Fatal("empty secret accepted")
	}
	if VerifyArtifactToken(testSecret, "", token, exp, now) {
		t.Fatal("empty artifact id accepted")
	}
	if VerifyArtifactToken(testSecret, artifactID, "", exp, now) {
		t.Fatal("empty token accepted")
	}
	if VerifyArtifactToken(testSecret, artifactID, token, 0, now) {
		t.Fatal("zero exp accepted")
	}
	if VerifyArtifactToken(testSecret, artifactID, token, exp, time.Unix(exp+10, 0)) {
		t.Fatal("expired token accepted")
	}
	if strings.TrimSpace(token) == "" {
		t.Fatal("signed token must not be empty")
	}
}

func TestSignArtifactTokenEmptyInputs(t *testing.T) {
	if token, _ := SignArtifactToken("", "id", time.Hour); token != "" {
		t.Fatalf("expected empty token for empty secret, got %q", token)
	}
	if token, _ := SignArtifactToken(testSecret, "", time.Hour); token != "" {
		t.Fatalf("expected empty token for empty artifact id, got %q", token)
	}
}

func flipHex(c byte) string {
	if c == '0' {
		return "1"
	}
	return "0"
}
