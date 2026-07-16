package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"

	"rc_reginvolver/db"
	"rc_reginvolver/static"
)

type Server struct {
	db *db.DB
}

func NewServer(database *db.DB) *Server {
	return &Server{db: database}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/deliver", s.authMiddleware(s.HandleDeliver))
	mux.HandleFunc("GET /api/v1/tasks", s.authMiddleware(s.HandleGetTasks))
	mux.HandleFunc("GET /api/v1/tasks/{id}/logs", s.authMiddleware(s.HandleGetTaskLogs))
	mux.HandleFunc("POST /api/v1/tasks/{id}/retry", s.authMiddleware(s.HandleRetryTask))

	// Mount embedded dashboard page
	mux.Handle("GET /dashboard/", http.StripPrefix("/dashboard/", http.FileServer(http.FS(static.Assets))))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/dashboard/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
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

	var taskID string
	if s.db != nil {
		headersJSON, err := json.Marshal(req.Headers)
		if err != nil {
			http.Error(w, "failed to marshal headers", http.StatusInternalServerError)
			return
		}

		metadataJSON, err := json.Marshal(req.Metadata)
		if err != nil {
			http.Error(w, "failed to marshal metadata", http.StatusInternalServerError)
			return
		}

		err = s.db.QueryRowContext(r.Context(), `
			INSERT INTO notifications (target_url, method, headers, body, metadata, max_retries, status)
			VALUES ($1, $2, $3, $4, $5, $6, 'pending')
			RETURNING id
		`, req.TargetURL, req.Method, headersJSON, req.Body, metadataJSON, req.MaxRetries).Scan(&taskID)

		if err != nil {
			http.Error(w, "failed to save notification: "+err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		taskID = "00000000-0000-0000-0000-000000000000"
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{
		"task_id": taskID,
		"status":  "pending",
	})
}
