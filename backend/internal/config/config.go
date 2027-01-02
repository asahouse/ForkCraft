// 模块职责：进程配置加载——go-api（Load）与 go-sandbox（LoadSandbox）从环境变量
// 读取端口 / DB / Redis / JWT / 沙盒签名密钥等配置，并做生产环境安全校验。
// 调用链路：cmd/api/main.go、cmd/sandbox/main.go → Load / LoadSandbox → os.Getenv。
// 关键不变量 / 安全边界：
//   - APP_ENV=production 时 JWT_SECRET 与沙盒签名密钥（SANDBOX_SIGNING_SECRET，
//     兼容旧名 SANDBOX_SECRET）必须显式配置且不得使用开发兜底值，否则拒绝启动；
//   - 沙盒签名密钥由 go-api（签发）与 go-sandbox（验签）共享，两进程必须一致；
//   - 生产环境未配置 FrameAncestors 时回退 'none'（拒绝任何嵌入），而非放开；
//   - 报错信息只含环境变量名，绝不回显密钥原文，可安全落日志。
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

	// DevSandboxSecret is an obviously insecure development fallback shared by
	// go-api (token signing) and go-sandbox (token verification). It MUST NEVER
	// be used in production; both Load and LoadSandbox reject it.
	DevSandboxSecret = "forkcraft-dev-only-insecure-sandbox-secret-not-for-production"

	// DefaultDevSandboxOrigin / DefaultDevFrameAncestors are development-only defaults.
	DefaultDevSandboxOrigin   = "http://sandbox.localhost"
	DefaultDevFrameAncestors  = "http://localhost http://localhost:3000"
	DefaultSandboxPort        = "8090"
	SandboxOriginEnvKey       = "SANDBOX_ORIGIN"
	SandboxFrameAncestorsKey  = "SANDBOX_FRAME_ANCESTORS"
	SandboxLegacyAncestorsKey = "FRAME_ANCESTORS"
)

type Config struct {
	Port           string
	DatabaseURL    string
	RedisAddr      string
	JWTSecret      string
	AppEnv         string
	InviteCodes    map[string]struct{}
	ModerationMock bool

	SandboxSecret  string
	SandboxOrigin  string
	FrameAncestors string
}

// SandboxConfig holds the minimal configuration required by cmd/sandbox.
type SandboxConfig struct {
	Port           string
	DatabaseURL    string
	Secret         string
	FrameAncestors string
	AppEnv         string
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

	cfg.SandboxSecret = firstEnv("SANDBOX_SIGNING_SECRET", "SANDBOX_SECRET")
	if cfg.SandboxSecret == "" {
		if cfg.AppEnv == EnvProduction {
			return Config{}, fmt.Errorf("SANDBOX_SECRET must be set when APP_ENV=production")
		}
		cfg.SandboxSecret = DevSandboxSecret
	}
	if cfg.AppEnv == EnvProduction && cfg.SandboxSecret == DevSandboxSecret {
		return Config{}, fmt.Errorf("SANDBOX_SECRET must not use the development fallback when APP_ENV=production")
	}

	cfg.SandboxOrigin = strings.TrimSpace(os.Getenv(SandboxOriginEnvKey))
	if cfg.SandboxOrigin == "" {
		if cfg.AppEnv == EnvProduction {
			return Config{}, fmt.Errorf("SANDBOX_ORIGIN must be set when APP_ENV=production")
		}
		cfg.SandboxOrigin = DefaultDevSandboxOrigin
	}

	cfg.FrameAncestors = firstEnv(SandboxFrameAncestorsKey, SandboxLegacyAncestorsKey)
	if cfg.FrameAncestors == "" {
		if cfg.AppEnv == EnvProduction {
			// Safe fallback: refuse embedding by any origin until explicitly configured.
			cfg.FrameAncestors = "'none'"
		} else {
			cfg.FrameAncestors = DefaultDevFrameAncestors
		}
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

// LoadSandbox loads configuration for the standalone sandbox renderer.
func LoadSandbox() (SandboxConfig, error) {
	appEnv := strings.ToLower(getEnv("APP_ENV", EnvDevelopment))

	secret := firstEnv("SANDBOX_SIGNING_SECRET", "SANDBOX_SECRET")
	if secret == "" {
		if appEnv == EnvProduction {
			return SandboxConfig{}, fmt.Errorf("SANDBOX_SECRET must be set when APP_ENV=production")
		}
		secret = DevSandboxSecret
	}
	if appEnv == EnvProduction && secret == DevSandboxSecret {
		return SandboxConfig{}, fmt.Errorf("SANDBOX_SECRET must not use the development fallback when APP_ENV=production")
	}

	frameAncestors := firstEnv(SandboxFrameAncestorsKey, SandboxLegacyAncestorsKey)
	if frameAncestors == "" {
		if appEnv == EnvProduction {
			frameAncestors = "'none'"
		} else {
			frameAncestors = DefaultDevFrameAncestors
		}
	}

	return SandboxConfig{
		Port:           getEnv("SANDBOX_PORT", DefaultSandboxPort),
		DatabaseURL:    firstEnv("SANDBOX_DATABASE_URL", "DATABASE_URL"),
		Secret:         secret,
		FrameAncestors: frameAncestors,
		AppEnv:         appEnv,
	}, nil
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

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}
