package worker

import (
	"context"
	"os"
	"testing"

	"rc_reginvolver/db"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPollerFetchTasks(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}

	database, err := db.InitDB(connStr)
	if err != nil {
		t.Fatalf("failed to initialize db: %v", err)
	}
	defer database.Close()

	// Clean up table
	_, _ = database.Exec("DELETE FROM notifications")

	// Insert test data
	// 1. Pending and due (should fetch)
	var id1 string
	err = database.QueryRow(`
		INSERT INTO notifications (target_url, status, next_retry_at) 
		VALUES ('https://example.com/1', 'pending', NOW() - INTERVAL '10 seconds') 
		RETURNING id
	`).Scan(&id1)
	if err != nil {
		t.Fatalf("failed to insert test data: %v", err)
	}

	// 2. Retrying and due (should fetch)
	var id2 string
	err = database.QueryRow(`
		INSERT INTO notifications (target_url, status, next_retry_at) 
		VALUES ('https://example.com/2', 'retrying', NOW() - INTERVAL '5 seconds') 
		RETURNING id
	`).Scan(&id2)
	if err != nil {
		t.Fatalf("failed to insert test data: %v", err)
	}

	// 3. Pending but in the future (should NOT fetch)
	_, err = database.Exec(`
		INSERT INTO notifications (target_url, status, next_retry_at) 
		VALUES ('https://example.com/3', 'pending', NOW() + INTERVAL '10 minutes')
	`)
	if err != nil {
		t.Fatalf("failed to insert test data: %v", err)
	}

	// 4. Success status (should NOT fetch)
	_, err = database.Exec(`
		INSERT INTO notifications (target_url, status, next_retry_at) 
		VALUES ('https://example.com/4', 'success', NOW() - INTERVAL '10 seconds')
	`)
	if err != nil {
		t.Fatalf("failed to insert test data: %v", err)
	}

	poller := NewPoller(database)

	// Fetch tasks in a transaction
	tx, err := database.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer tx.Rollback()

	tasks, err := poller.FetchTasks(context.Background(), tx, 10)
	if err != nil {
		t.Fatalf("FetchTasks failed: %v", err)
	}

	if len(tasks) != 2 {
		t.Errorf("expected 2 tasks, got %d", len(tasks))
	}

	found1 := false
	found2 := false
	for _, task := range tasks {
		if task.ID == id1 {
			found1 = true
		}
		if task.ID == id2 {
			found2 = true
		}
	}

	if !found1 {
		t.Errorf("expected to fetch task %s", id1)
	}
	if !found2 {
		t.Errorf("expected to fetch task %s", id2)
	}
}

func TestPollerConcurrencySkipLocked(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}

	database, err := db.InitDB(connStr)
	if err != nil {
		t.Fatalf("failed to initialize db: %v", err)
	}
	defer database.Close()

	// Clean up table
	_, _ = database.Exec("DELETE FROM notifications")

	// Insert 2 pending tasks
	_, _ = database.Exec(`
		INSERT INTO notifications (target_url, status, next_retry_at) 
		VALUES ('https://example.com/a', 'pending', NOW() - INTERVAL '5 seconds'),
		       ('https://example.com/b', 'pending', NOW() - INTERVAL '5 seconds')
	`)

	poller := NewPoller(database)

	// Tx 1 fetches 1 task with limit 1
	tx1, err := database.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("tx1 begin failed: %v", err)
	}
	defer tx1.Rollback()

	tasks1, err := poller.FetchTasks(context.Background(), tx1, 1)
	if err != nil {
		t.Fatalf("tx1 FetchTasks failed: %v", err)
	}
	if len(tasks1) != 1 {
		t.Fatalf("expected tx1 to fetch 1 task, got %d", len(tasks1))
	}

	// Tx 2 (concurrent) fetches with limit 1. It should skip the locked one and fetch the other one!
	tx2, err := database.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("tx2 begin failed: %v", err)
	}
	defer tx2.Rollback()

	tasks2, err := poller.FetchTasks(context.Background(), tx2, 1)
	if err != nil {
		t.Fatalf("tx2 FetchTasks failed: %v", err)
	}
	if len(tasks2) != 1 {
		t.Fatalf("expected tx2 to fetch 1 task, got %d", len(tasks2))
	}

	// Make sure they fetched different tasks
	if tasks1[0].ID == tasks2[0].ID {
		t.Errorf("both transactions fetched the same task: %s", tasks1[0].ID)
	}
}
