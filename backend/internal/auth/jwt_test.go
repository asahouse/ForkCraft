package auth

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

const testUserID = "11111111-2222-3333-4444-555555555555"

func TestSignAndParse(t *testing.T) {
	secret := []byte("unit-test-secret-key")
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	token, err := Sign(secret, testUserID, time.Hour, now)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}
	if strings.Count(token, ".") != 2 {
		t.Fatalf("token is not a 3-part JWT: %q", token)
	}

	claims, err := Parse(secret, token, now.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if claims.Sub != testUserID {
		t.Errorf("Sub = %q, want %q", claims.Sub, testUserID)
	}
	if claims.Iat != now.Unix() {
		t.Errorf("Iat = %d, want %d", claims.Iat, now.Unix())
	}
	if claims.Exp != now.Add(time.Hour).Unix() {
		t.Errorf("Exp = %d, want %d", claims.Exp, now.Add(time.Hour).Unix())
	}
}

func TestParseExpired(t *testing.T) {
	secret := []byte("unit-test-secret-key")
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	token, err := Sign(secret, testUserID, time.Minute, now)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}

	_, err = Parse(secret, token, now.Add(2*time.Minute))
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("Parse() error = %v, want ErrTokenExpired", err)
	}

	// Exactly at exp is expired.
	_, err = Parse(secret, token, now.Add(time.Minute))
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("Parse() at exp error = %v, want ErrTokenExpired", err)
	}
}

func TestParseTamperedSignature(t *testing.T) {
	secret := []byte("unit-test-secret-key")
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	token, err := Sign(secret, testUserID, time.Hour, now)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}
	parts := strings.Split(token, ".")
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	sig[0] ^= 0xFF
	tampered := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sig)

	if _, err := Parse(secret, tampered, now.Add(time.Minute)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Parse(tampered signature) error = %v, want ErrInvalidToken", err)
	}

	// Wrong secret must also fail.
	if _, err := Parse([]byte("another-secret"), token, now.Add(time.Minute)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Parse(wrong secret) error = %v, want ErrInvalidToken", err)
	}

	// Tampered payload with original signature must fail.
	other, _ := Sign(secret, "99999999-2222-3333-4444-555555555555", time.Hour, now)
	otherParts := strings.Split(other, ".")
	swapped := parts[0] + "." + otherParts[1] + "." + parts[2]
	if _, err := Parse(secret, swapped, now.Add(time.Minute)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Parse(tampered payload) error = %v, want ErrInvalidToken", err)
	}
}

func TestParseRejectsMalformedAndUnexpectedAlg(t *testing.T) {
	secret := []byte("unit-test-secret-key")
	now := time.Now()

	headerNone := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"` + testUserID + `","iat":1,"exp":9999999999}`))
	cases := map[string]string{
		"empty":     "",
		"two parts": headerNone + "." + payload,
		"alg none":  headerNone + "." + payload + ".",
		"bad b64":   "!!!." + payload + ".sig",
		"bad json":  base64.RawURLEncoding.EncodeToString([]byte("not-json")) + "." + payload + ".sig",
	}
	for name, token := range cases {
		if _, err := Parse(secret, token, now); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: Parse() error = %v, want ErrInvalidToken", name, err)
		}
	}
}
