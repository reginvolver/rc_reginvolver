package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"rc_reginvolver/api"
	"rc_reginvolver/db"
	"rc_reginvolver/worker"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestE2EIntegration(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}
	t.Setenv("REGINVOLVER_API_KEY", "e2e-secret-key")

	// 1. Initialize DB
	database, err := db.InitDB(connStr)
	if err != nil {
		t.Fatalf("failed to initialize db: %v", err)
	}
	defer database.Close()

	// Clean tables
	_, _ = database.Exec("DELETE FROM delivery_logs")
	_, _ = database.Exec("DELETE FROM notifications")

	// 2. Start HTTP mock receiver for notifications
	var mu int
	mockReceiverCalls := 0
	mockReceiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu++
		mockReceiverCalls++
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer mockReceiver.Close()

	// 3. Start API Server
	server := api.NewServer(database)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	apiServer := httptest.NewServer(mux)
	defer apiServer.Close()

	// 4. Start background Engine
	engine := worker.NewEngine(database, 4, 100.0, 100)
	engine.Start()
	defer engine.Stop()

	// 5. POST a valid notification request to Ingestion API
	client := &http.Client{}
	payload := fmt.Sprintf(`{
		"target_url": "%s/notify-me",
		"method": "POST",
		"headers": {
			"Content-Type": "application/json"
		},
		"body": "{\"alert\":\"e2e_event\"}",
		"metadata": {
			"env": "testing"
		},
		"max_retries": 2
	}`, mockReceiver.URL)

	req, err := http.NewRequest("POST", apiServer.URL+"/api/v1/deliver", bytes.NewBufferString(payload))
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", "e2e-secret-key")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("failed to send ingestion request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d", resp.StatusCode)
	}

	var ingestResp map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&ingestResp)
	taskID := ingestResp["task_id"]
	if taskID == "" {
		t.Fatalf("ingest response missing task_id")
	}

	// 6. Wait for worker engine to process task and mock receiver to get called
	deadline := time.Now().Add(3 * time.Second)
	success := false
	for time.Now().Before(deadline) {
		if mockReceiverCalls > 0 {
			success = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if !success {
		t.Fatalf("mock receiver did not receive notification after 3 seconds")
	}

	// 7. Verify database state
	var status string
	err = database.QueryRow("SELECT status FROM notifications WHERE id = $1", taskID).Scan(&status)
	if err != nil {
		t.Fatalf("failed to query task status: %v", err)
	}
	if status != "success" {
		t.Errorf("expected task status to be success, got %s", status)
	}

	// Check delivery log exists
	var logCount int
	err = database.QueryRow("SELECT COUNT(*) FROM delivery_logs WHERE notification_id = $1", taskID).Scan(&logCount)
	if err != nil {
		t.Fatalf("failed to query delivery logs: %v", err)
	}
	if logCount != 1 {
		t.Errorf("expected 1 delivery log, got %d", logCount)
	}

	// 8. Test manual retry logic E2E
	// Fail the task manually in DB first to simulate dead-letter
	_, _ = database.Exec("UPDATE notifications SET status = 'failed' WHERE id = $1", taskID)

	// Call POST /api/v1/tasks/{id}/retry
	reqRetry, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/v1/tasks/%s/retry", apiServer.URL, taskID), nil)
	reqRetry.Header.Set("X-API-Key", "e2e-secret-key")
	respRetry, err := client.Do(reqRetry)
	if err != nil {
		t.Fatalf("failed to trigger E2E manual retry: %v", err)
	}
	defer respRetry.Body.Close()

	if respRetry.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from manual retry endpoint, got %d", respRetry.StatusCode)
	}

	// Wait for worker engine to re-deliver
	deadlineRetry := time.Now().Add(3 * time.Second)
	successRetry := false
	for time.Now().Before(deadlineRetry) {
		var statusRetry string
		_ = database.QueryRow("SELECT status FROM notifications WHERE id = $1", taskID).Scan(&statusRetry)
		if statusRetry == "success" {
			successRetry = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if !successRetry {
		t.Errorf("manual retry failed to drive task back to success status")
	}

	// Verify we got 2 attempts logged now
	err = database.QueryRow("SELECT COUNT(*) FROM delivery_logs WHERE notification_id = $1", taskID).Scan(&logCount)
	if err != nil {
		t.Fatalf("failed to query delivery logs count: %v", err)
	}
	if logCount != 2 {
		t.Errorf("expected 2 total delivery logs after manual retry, got %d", logCount)
	}
}

// Dummy main so the package is buildable as an executable if required
func main() {
	fmt.Println("RegInvolver E2E test suite. Run using 'go test'.")
}
