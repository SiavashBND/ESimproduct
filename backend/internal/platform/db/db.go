// Package db provides PostgreSQL connectivity and migrations.
package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Connect opens a pgx pool and verifies connectivity.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// Migrate applies all pending embedded migrations.
func Migrate(ctx context.Context, url string) error {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return err
	}
	sdb := stdlib.OpenDB(*cfg.ConnConfig)
	defer sdb.Close()
	return migrateDB(ctx, sdb, func(p *goose.Provider) error { _, err := p.Up(ctx); return err })
}

// MigrateDown rolls back the most recent migration.
func MigrateDown(ctx context.Context, url string) error {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return err
	}
	sdb := stdlib.OpenDB(*cfg.ConnConfig)
	defer sdb.Close()
	return migrateDB(ctx, sdb, func(p *goose.Provider) error { _, err := p.Down(ctx); return err })
}

func migrateDB(_ context.Context, sdb *sql.DB, run func(*goose.Provider) error) error {
	fsys, err := subFS()
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sdb, fsys)
	if err != nil {
		return err
	}
	return run(p)
}
