package db

import (
	"context"
	"database/sql"
	_ "embed"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/000001_init.up.sql
var initSQL string

type DB struct {
	*sql.DB
}

// InitDB initializes a connection pool to the database and verifies it with a ping.
func InitDB(connStr string) (*DB, error) {
	sqlDB, err := sql.Open("pgx", connStr)
	if err != nil {
		return nil, err
	}

	// Configure pool parameters
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(25)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)

	// Set a timeout for the ping to avoid hanging indefinitely if the host is down
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, err
	}

	// Run embedded migration
	if _, err := sqlDB.ExecContext(ctx, initSQL); err != nil {
		sqlDB.Close()
		return nil, err
	}

	return &DB{sqlDB}, nil
}
