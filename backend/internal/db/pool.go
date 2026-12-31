package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotConfigured = errors.New("database not configured")

type Pool struct {
	pool *pgxpool.Pool
}

// New creates a pgx connection pool. An empty databaseURL returns (nil, nil)
// so the API can still boot and report "unconfigured" in /health.
func New(ctx context.Context, databaseURL string) (*Pool, error) {
	databaseURL = strings.TrimSpace(databaseURL)
	if databaseURL == "" {
		return nil, nil
	}

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// Do not wrap the underlying error: it may echo the raw DSN containing credentials.
		return nil, fmt.Errorf("invalid DATABASE_URL")
	}
	cfg.MaxConns = 10
	cfg.MinConns = 0
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 30 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool failed")
	}
	return &Pool{pool: pool}, nil
}

func (p *Pool) Ping(ctx context.Context) error {
	if p == nil || p.pool == nil {
		return ErrNotConfigured
	}
	return p.pool.Ping(ctx)
}

func (p *Pool) Close() {
	if p != nil && p.pool != nil {
		p.pool.Close()
	}
}

// Raw exposes the underlying pgxpool.Pool for packages that run queries.
// Returns nil when the pool is not configured.
func (p *Pool) Raw() *pgxpool.Pool {
	if p == nil {
		return nil
	}
	return p.pool
}
