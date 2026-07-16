package worker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"rc_reginvolver/db"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestEngineWorkerPool(t *testing.T) {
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
	_, _ = database.Exec("DELETE FROM delivery_logs")

	// Set up mock HTTP server to receive deliveries
	var mu sync.Mutex
	receivedPaths := make(map[string]int)
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		receivedPaths[r.URL.Path]++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer mockServer.Close()

	// Insert 3 pending tasks pointing to mock server
	for i := 1; i <= 3; i++ {
		targetURL := fmt.Sprintf("%s/task-%d", mockServer.URL, i)
		_, err = database.Exec(`
			INSERT INTO notifications (target_url, method, status, next_retry_at) 
			VALUES ($1, 'POST', 'pending', NOW() - INTERVAL '1 second')
		`, targetURL)
		if err != nil {
			t.Fatalf("failed to insert notification %d: %v", i, err)
		}
	}

	// Create and start Engine with pool size = 2, QPS = 100
	engine := NewEngine(database, 2, 100.0, 100)
	engine.Start()
	defer engine.Stop()

	// Wait for processing to complete (up to 3 seconds)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count := len(receivedPaths)
		mu.Unlock()
		if count == 3 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	mu.Lock()
	count := len(receivedPaths)
	mu.Unlock()

	if count != 3 {
		t.Errorf("expected mock server to receive 3 distinct requests, got %d", count)
	}

	// Verify all tasks in DB are now updated to success
	var successCount int
	err = database.QueryRow("SELECT COUNT(*) FROM notifications WHERE status = 'success'").Scan(&successCount)
	if err != nil {
		t.Fatalf("failed to query success count: %v", err)
	}
	if successCount != 3 {
		t.Errorf("expected 3 tasks to be marked success, got %d", successCount)
	}
}
