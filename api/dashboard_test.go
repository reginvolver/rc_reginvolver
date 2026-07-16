package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"rc_reginvolver/db"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestDashboardAPI(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}
	t.Setenv("REGINVOLVER_API_KEY", "test-key")

	database, err := db.InitDB(connStr)
	if err != nil {
		t.Fatalf("failed to initialize db: %v", err)
	}
	defer database.Close()

	// Clean up tables
	_, _ = database.Exec("DELETE FROM delivery_logs")
	_, _ = database.Exec("DELETE FROM notifications")

	server := NewServer(database)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// Insert test data
	var taskID string
	err = database.QueryRow(`
		INSERT INTO notifications (target_url, status, max_retries, retry_count, metadata)
		VALUES ('https://api.test.com/endpoint-a', 'failed', 3, 3, '{"order_id": "ord-777", "customer": "John Doe"}')
		RETURNING id
	`).Scan(&taskID)
	if err != nil {
		t.Fatalf("failed to insert test notification: %v", err)
	}

	// Insert audit log
	_, err = database.Exec(`
		INSERT INTO delivery_logs (notification_id, attempt, status_code, error_message, duration_ms)
		VALUES ($1, 1, 500, 'Internal Server Error', 150)
	`, taskID)
	if err != nil {
		t.Fatalf("failed to insert test log: %v", err)
	}

	// 1. Test GET /api/v1/tasks list
	reqList := httptest.NewRequest("GET", "/api/v1/tasks", nil)
	reqList.Header.Set("X-API-Key", "test-key")
	rrList := httptest.NewRecorder()
	mux.ServeHTTP(rrList, reqList)

	if rrList.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/tasks failed with status: %d", rrList.Code)
	}

	var listResult struct {
		Tasks []map[string]interface{} `json:"tasks"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(rrList.Body.Bytes(), &listResult); err != nil {
		t.Fatalf("failed to parse task list response: %v", err)
	}
	if listResult.Total != 1 {
		t.Errorf("expected total 1, got %d", listResult.Total)
	}

	// Test Search filter by metadata
	reqSearch := httptest.NewRequest("GET", "/api/v1/tasks?search=ord-777", nil)
	reqSearch.Header.Set("X-API-Key", "test-key")
	rrSearch := httptest.NewRecorder()
	mux.ServeHTTP(rrSearch, reqSearch)
	var searchResult struct {
		Tasks []map[string]interface{} `json:"tasks"`
		Total int                      `json:"total"`
	}
	_ = json.Unmarshal(rrSearch.Body.Bytes(), &searchResult)
	if searchResult.Total != 1 {
		t.Errorf("expected search result to find task, got total %d", searchResult.Total)
	}

	// 2. Test GET /api/v1/tasks/{id}/logs details
	reqLogs := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/tasks/%s/logs", taskID), nil)
	reqLogs.Header.Set("X-API-Key", "test-key")
	rrLogs := httptest.NewRecorder()
	mux.ServeHTTP(rrLogs, reqLogs)

	if rrLogs.Code != http.StatusOK {
		t.Fatalf("GET task logs failed with status: %d", rrLogs.Code)
	}

	var logsResult []map[string]interface{}
	if err := json.Unmarshal(rrLogs.Body.Bytes(), &logsResult); err != nil {
		t.Fatalf("failed to parse logs response: %v", err)
	}
	if len(logsResult) != 1 {
		t.Errorf("expected 1 log, got %d", len(logsResult))
	}
	if logsResult[0]["status_code"].(float64) != 500 {
		t.Errorf("expected status code 500, got %v", logsResult[0]["status_code"])
	}

	// 3. Test POST /api/v1/tasks/{id}/retry manual retry
	reqRetry := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/tasks/%s/retry", taskID), nil)
	reqRetry.Header.Set("X-API-Key", "test-key")
	rrRetry := httptest.NewRecorder()
	mux.ServeHTTP(rrRetry, reqRetry)

	if rrRetry.Code != http.StatusOK {
		t.Fatalf("POST retry failed with status: %d. Body: %s", rrRetry.Code, rrRetry.Body.String())
	}

	// Check DB updated state
	var status string
	var retryCount int
	err = database.QueryRowContext(context.Background(), `
		SELECT status, retry_count FROM notifications WHERE id = $1
	`, taskID).Scan(&status, &retryCount)
	if err != nil {
		t.Fatalf("failed to query updated task state: %v", err)
	}

	if status != "pending" {
		t.Errorf("expected status to be reset to pending, got %s", status)
	}
	if retryCount != 0 {
		t.Errorf("expected retry_count to be reset to 0, got %d", retryCount)
	}
}

func TestDashboardFrontendHTML(t *testing.T) {
	server := NewServer(nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	req := httptest.NewRequest("GET", "/dashboard/", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rr.Code)
	}

	body := rr.Body.String()
	if !strings.Contains(body, "RegInvolver") {
		t.Errorf("expected dashboard html body to contain 'RegInvolver', got: %s", body)
	}
}
