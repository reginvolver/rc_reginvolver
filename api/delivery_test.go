package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"rc_reginvolver/db"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestHandleDeliverValidation(t *testing.T) {
	t.Setenv("REGINVOLVER_API_KEY", "test-key")
	server := NewServer(nil) // Passing nil DB for validation testing

	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	tests := []struct {
		name           string
		payload        string
		expectedStatus int
	}{
		{
			name:           "Empty Target URL",
			payload:        `{"target_url": "", "method": "POST"}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Invalid Target URL format",
			payload:        `{"target_url": "not-a-url", "method": "POST"}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Invalid HTTP Method",
			payload:        `{"target_url": "https://example.com", "method": "INVALID"}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Valid HTTP Methods (empty defaults to POST)",
			payload:        `{"target_url": "https://example.com"}`,
			expectedStatus: http.StatusAccepted, // Should succeed (or at least pass validation)
		},
		{
			name:           "Valid HTTP Methods explicitly set",
			payload:        `{"target_url": "https://example.com", "method": "PUT"}`,
			expectedStatus: http.StatusAccepted,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/deliver", bytes.NewBufferString(tt.payload))
			req.Header.Set("Content-Type", "application/json")
			// Set API Key header so auth doesn't fail (we will test auth in 2.2)
			req.Header.Set("X-API-Key", "test-key")

			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)

			// Note: For now, if we return StatusAccepted or StatusOK, both are success.
			// Let's assert the expected status code.
			if rr.Code != tt.expectedStatus {
				t.Errorf("expected status %d, got %d. Response: %s", tt.expectedStatus, rr.Code, rr.Body.String())
			}
		})
	}
}

func TestApiKeyMiddleware(t *testing.T) {
	// Set the environment variable for testing
	t.Setenv("REGINVOLVER_API_KEY", "prod-secret-key")

	server := NewServer(nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	tests := []struct {
		name           string
		apiKeyHeader   string
		expectedStatus int
	}{
		{
			name:           "Valid API Key",
			apiKeyHeader:   "prod-secret-key",
			expectedStatus: http.StatusAccepted,
		},
		{
			name:           "Invalid API Key",
			apiKeyHeader:   "wrong-key",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "Missing API Key",
			apiKeyHeader:   "",
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := `{"target_url": "https://example.com"}`
			req := httptest.NewRequest("POST", "/api/v1/deliver", bytes.NewBufferString(payload))
			req.Header.Set("Content-Type", "application/json")
			if tt.apiKeyHeader != "" {
				req.Header.Set("X-API-Key", tt.apiKeyHeader)
			}

			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)

			if rr.Code != tt.expectedStatus {
				t.Errorf("expected status %d, got %d", tt.expectedStatus, rr.Code)
			}
		})
	}
}

func TestHandleDeliverSuccessAndPersistence(t *testing.T) {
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

	// Clean up table
	_, _ = database.Exec("DELETE FROM notifications")

	server := NewServer(database)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	payload := `{
		"target_url": "https://api.test-receiver.com/v1/alert",
		"method": "POST",
		"headers": {
			"Content-Type": "application/json",
			"Authorization": "Bearer token123"
		},
		"body": "{\"event\":\"user_signup\"}",
		"metadata": {
			"user_id": 999
		},
		"max_retries": 3
	}`

	req := httptest.NewRequest("POST", "/api/v1/deliver", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", "test-key")

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected status 202, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	taskID, ok := resp["task_id"].(string)
	if !ok || taskID == "" {
		t.Fatalf("response missing valid task_id: %v", resp)
	}

	// Verify persistence in DB
	var dbTargetURL, dbMethod, dbBody, dbStatus string
	var dbMaxRetries int
	var dbHeaders, dbMetadata []byte
	err = database.QueryRowContext(context.Background(), `
		SELECT target_url, method, headers, body, metadata, status, max_retries
		FROM notifications WHERE id = $1
	`, taskID).Scan(&dbTargetURL, &dbMethod, &dbHeaders, &dbBody, &dbMetadata, &dbStatus, &dbMaxRetries)

	if err != nil {
		t.Fatalf("failed to query notification from database: %v", err)
	}

	if dbTargetURL != "https://api.test-receiver.com/v1/alert" {
		t.Errorf("target_url mismatch: got %s", dbTargetURL)
	}
	if dbMethod != "POST" {
		t.Errorf("method mismatch: got %s", dbMethod)
	}
	if dbBody != `{"event":"user_signup"}` {
		t.Errorf("body mismatch: got %s", dbBody)
	}
	if dbStatus != "pending" {
		t.Errorf("status mismatch: got %s", dbStatus)
	}
	if dbMaxRetries != 3 {
		t.Errorf("max_retries mismatch: got %d", dbMaxRetries)
	}
}

