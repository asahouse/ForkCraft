package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	EnvDevelopment = "development"
	EnvProduction  = "production"

	// DefaultDevInviteCode is only injected when APP_ENV is not production.
	DefaultDevInviteCode = "FORK-BETA-001"

	// DevJWTSecret is an obviously insecure development fallback.
	// It MUST NEVER be used in production; Load rejects it when APP_ENV=production.
	DevJWTSecret = "forkcraft-dev-only-insecure-jwt-secret-not-for-production"
)

type Config struct {
	Port           string
	DatabaseURL    string
	RedisAddr      string
	JWTSecret      string
	AppEnv         string
	InviteCodes    map[string]struct{}
	ModerationMock bool
}

func Load() (Config, error) {
	cfg := Config{
		Port:        getEnv("PORT", "8080"),
		DatabaseURL: strings.TrimSpace(os.Getenv("DATABASE_URL")),
		RedisAddr:   strings.TrimSpace(os.Getenv("REDIS_ADDR")),
		AppEnv:      strings.ToLower(getEnv("APP_ENV", EnvDevelopment)),
	}

	cfg.JWTSecret = strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if cfg.JWTSecret == "" {
		if cfg.AppEnv == EnvProduction {
			return Config{}, fmt.Errorf("JWT_SECRET must be set when APP_ENV=production")
		}
		cfg.JWTSecret = DevJWTSecret
	}
	if cfg.AppEnv == EnvProduction && cfg.JWTSecret == DevJWTSecret {
		return Config{}, fmt.Errorf("JWT_SECRET must not use the development fallback when APP_ENV=production")
	}

	rawCodes := strings.TrimSpace(os.Getenv("INVITE_CODES"))
	if rawCodes == "" && cfg.AppEnv != EnvProduction {
		rawCodes = DefaultDevInviteCode
	}
	cfg.InviteCodes = make(map[string]struct{})
	for _, code := range strings.Split(rawCodes, ",") {
		code = strings.TrimSpace(code)
		if code != "" {
			cfg.InviteCodes[code] = struct{}{}
		}
	}

	rawMock := strings.TrimSpace(os.Getenv("MODERATION_MOCK"))
	if rawMock == "" {
		cfg.ModerationMock = cfg.AppEnv != EnvProduction
	} else {
		v, err := strconv.ParseBool(rawMock)
		if err != nil {
			return Config{}, fmt.Errorf("MODERATION_MOCK must be a boolean")
		}
		cfg.ModerationMock = v
	}

	return cfg, nil
}

func (c Config) IsProduction() bool {
	return c.AppEnv == EnvProduction
}

func (c Config) ValidInviteCode(code string) bool {
	_, ok := c.InviteCodes[strings.TrimSpace(code)]
	return ok
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
