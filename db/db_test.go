package db

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestMigrations(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}

	ctx := context.Background()
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	defer db.Close()

	// Clean up tables if they exist
	_, _ = db.Exec(`DROP TABLE IF EXISTS delivery_logs CASCADE`)
	_, _ = db.Exec(`DROP TABLE IF EXISTS notifications CASCADE`)

	// Read migration file
	migrationData, err := os.ReadFile("migrations/000001_init.up.sql")
	if err != nil {
		t.Fatalf("failed to read migration file: %v", err)
	}

	// Run migration
	_, err = db.ExecContext(ctx, string(migrationData))
	if err != nil {
		t.Fatalf("failed to run migration: %v", err)
	}

	// Assert table 'notifications' exists
	var exists bool
	err = db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT FROM information_schema.tables 
			WHERE table_schema = 'public' 
			AND table_name = 'notifications'
		);
	`).Scan(&exists)
	if err != nil || !exists {
		t.Errorf("table 'notifications' does not exist: %v", err)
	}

	// Assert table 'delivery_logs' exists
	err = db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT FROM information_schema.tables 
			WHERE table_schema = 'public' 
			AND table_name = 'delivery_logs'
		);
	`).Scan(&exists)
	if err != nil || !exists {
		t.Errorf("table 'delivery_logs' does not exist: %v", err)
	}
}

func TestInitDB(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}

	// First, let's test with a valid connection string
	database, err := InitDB(connStr)
	if err != nil {
		t.Fatalf("InitDB failed with valid connection string: %v", err)
	}
	defer database.Close()

	if err := database.Ping(); err != nil {
		t.Errorf("database ping failed: %v", err)
	}

	// Then, let's test with an invalid connection string to see if it returns an error
	_, err = InitDB("postgres://postgres:postgres@localhost:9999/nonexistent?sslmode=disable")
	if err == nil {
		t.Error("InitDB should fail with invalid connection string/host")
	}
}
