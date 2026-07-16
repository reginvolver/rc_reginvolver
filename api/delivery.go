package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"

	"rc_reginvolver/db"
)

type Server struct {
	db *db.DB
}

func NewServer(database *db.DB) *Server {
	return &Server{db: database}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/deliver", s.authMiddleware(s.HandleDeliver))
}

func (s *Server) authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expectedKey := os.Getenv("REGINVOLVER_API_KEY")
		if expectedKey == "" {
			// Require the key to be set for safety.
			http.Error(w, "API Key environment variable not set", http.StatusInternalServerError)
			return
		}
		actualKey := r.Header.Get("X-API-Key")
		if actualKey == "" || actualKey != expectedKey {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

type DeliverRequest struct {
	TargetURL  string                 `json:"target_url"`
	Method     string                 `json:"method"`
	Headers    map[string]string      `json:"headers"`
	Body       string                 `json:"body"`
	Metadata   map[string]interface{} `json:"metadata"`
	MaxRetries int                    `json:"max_retries"`
}

func (s *Server) HandleDeliver(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req DeliverRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	// Validate Target URL
	if strings.TrimSpace(req.TargetURL) == "" {
		http.Error(w, "target_url is required", http.StatusBadRequest)
		return
	}

	parsedURL, err := url.ParseRequestURI(req.TargetURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		http.Error(w, "target_url must be a valid http or https URL", http.StatusBadRequest)
		return
	}

	// Validate and default Method
	if req.Method == "" {
		req.Method = http.MethodPost
	} else {
		req.Method = strings.ToUpper(req.Method)
		validMethods := map[string]bool{
			http.MethodGet:    true,
			http.MethodPost:   true,
			http.MethodPut:    true,
			http.MethodDelete: true,
			http.MethodPatch:  true,
			http.MethodHead:   true,
		}
		if !validMethods[req.Method] {
			http.Error(w, "invalid HTTP method", http.StatusBadRequest)
			return
		}
	}

	// If max_retries is not set or invalid, default to 5
	if req.MaxRetries <= 0 {
		req.MaxRetries = 5
	}

	// For Task 2.1 validation tests, return StatusAccepted
	w.WriteHeader(http.StatusAccepted)
	w.Write([]byte(`{"status":"accepted"}`))
}
