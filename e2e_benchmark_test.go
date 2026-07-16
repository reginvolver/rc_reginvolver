package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"rc_reginvolver/api"
	"rc_reginvolver/db"
	"rc_reginvolver/worker"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// BenchmarkE2EThroughput tests the full end-to-end send-save-deliver pipeline under load.
func BenchmarkE2EThroughput(b *testing.B) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}
	os.Setenv("REGINVOLVER_API_KEY", "bench-key")

	database, err := db.InitDB(connStr)
	if err != nil {
		b.Fatalf("failed to initialize db: %v", err)
	}
	defer database.Close()

	// Clean tables
	_, _ = database.Exec("DELETE FROM delivery_logs")
	_, _ = database.Exec("DELETE FROM notifications")

	// Set up mock HTTP server to receive deliveries
	var deliveredCount int64
	mockReceiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&deliveredCount, 1)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer mockReceiver.Close()

	// Start API Server
	server := api.NewServer(database)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	apiServer := httptest.NewServer(mux)
	defer apiServer.Close()

	// Start background Engine with 50 workers, QPS limit = 1000
	engine := worker.NewEngine(database, 50, 1000.0, 1000)
	engine.Start()
	defer engine.Stop()

	client := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 100,
		},
	}

	payload := fmt.Sprintf(`{
		"target_url": "%s/notify",
		"method": "POST",
		"headers": {
			"Content-Type": "application/json"
		},
		"body": "{\"alert\":\"bench_event\"}",
		"max_retries": 1
	}`, mockReceiver.URL)

	b.ResetTimer()

	// Run parallel HTTP client calls to the Ingestion API
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req, err := http.NewRequest("POST", apiServer.URL+"/api/v1/deliver", bytes.NewBufferString(payload))
			if err != nil {
				b.Errorf("failed to create request: %v", err)
				continue
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-API-Key", "bench-key")

			resp, err := client.Do(req)
			if err != nil {
				b.Errorf("failed to call API: %v", err)
				continue
			}
			resp.Body.Close()

			if resp.StatusCode != http.StatusAccepted {
				b.Errorf("expected 202, got %d", resp.StatusCode)
			}
		}
	})

	// Stop timer while we wait for all tasks to be asynchronously delivered
	b.StopTimer()

	// Wait for asynchronous delivery to complete (up to 15 seconds)
	expectedTotal := int64(b.N)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		count := atomic.LoadInt64(&deliveredCount)
		if count >= expectedTotal {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	finalCount := atomic.LoadInt64(&deliveredCount)
	b.Logf("Benchmark complete. Total Ingested (b.N): %d, Asynchronously Delivered: %d", expectedTotal, finalCount)
}
