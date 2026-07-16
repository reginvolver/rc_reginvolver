package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleDeliverValidation(t *testing.T) {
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
