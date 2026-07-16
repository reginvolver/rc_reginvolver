package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type TaskResponse struct {
	ID          string                 `json:"id"`
	TargetURL   string                 `json:"target_url"`
	Method      string                 `json:"method"`
	Headers     map[string]string      `json:"headers"`
	Body        string                 `json:"body"`
	Metadata    map[string]interface{} `json:"metadata"`
	Status      string                 `json:"status"`
	RetryCount  int                    `json:"retry_count"`
	MaxRetries  int                    `json:"max_retries"`
	NextRetryAt string                 `json:"next_retry_at"`
	CreatedAt   string                 `json:"created_at"`
	UpdatedAt   string                 `json:"updated_at"`
}

// HandleGetTasks returns a paginated, filterable, and searchable list of notification tasks.
func (s *Server) HandleGetTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse query params
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page <= 0 {
		page = 1
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	offset := (page - 1) * limit

	status := q.Get("status")
	search := q.Get("search")

	// Query count
	var total int
	err := s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*)
		FROM notifications
		WHERE ($1 = '' OR status = $1)
		  AND ($2 = '' OR target_url ILIKE '%' || $2 || '%' OR metadata::text ILIKE '%' || $2 || '%')
	`, status, search).Scan(&total)
	if err != nil {
		http.Error(w, "failed to query total tasks count: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Query rows
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, target_url, method, headers, COALESCE(body, ''), metadata, status, retry_count, max_retries, next_retry_at, created_at, updated_at
		FROM notifications
		WHERE ($1 = '' OR status = $1)
		  AND ($2 = '' OR target_url ILIKE '%' || $2 || '%' OR metadata::text ILIKE '%' || $2 || '%')
		ORDER BY created_at DESC
		LIMIT $3 OFFSET $4
	`, status, search, limit, offset)
	if err != nil {
		http.Error(w, "failed to query tasks list: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var tasks []TaskResponse
	for rows.Next() {
		var t TaskResponse
		var headersRaw, metadataRaw []byte
		var nextRetryAt, createdAt, updatedAt time.Time
		err := rows.Scan(
			&t.ID,
			&t.TargetURL,
			&t.Method,
			&headersRaw,
			&t.Body,
			&metadataRaw,
			&t.Status,
			&t.RetryCount,
			&t.MaxRetries,
			&nextRetryAt,
			&createdAt,
			&updatedAt,
		)
		if err != nil {
			http.Error(w, "failed to scan task row: "+err.Error(), http.StatusInternalServerError)
			return
		}

		_ = json.Unmarshal(headersRaw, &t.Headers)
		_ = json.Unmarshal(metadataRaw, &t.Metadata)

		// Format dates safely
		t.NextRetryAt = nextRetryAt.Format(time.RFC3339)
		t.CreatedAt = createdAt.Format(time.RFC3339)
		t.UpdatedAt = updatedAt.Format(time.RFC3339)

		tasks = append(tasks, t)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"tasks": tasks,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

type LogResponse struct {
	ID              int64                  `json:"id"`
	Attempt         int                    `json:"attempt"`
	StatusCode      *int                   `json:"status_code"`
	ErrorMessage    *string                `json:"error_message"`
	DurationMs      int                    `json:"duration_ms"`
	ResponseHeaders map[string]interface{} `json:"response_headers"`
	ResponseBody    string                 `json:"response_body"`
	CreatedAt       string                 `json:"created_at"`
}

// HandleGetTaskLogs returns the history of delivery attempts for a task.
func (s *Server) HandleGetTaskLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	taskID := r.PathValue("id")
	if taskID == "" {
		http.Error(w, "task ID is required", http.StatusBadRequest)
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, attempt, status_code, error_message, duration_ms, response_headers, response_body, created_at
		FROM delivery_logs
		WHERE notification_id = $1
		ORDER BY attempt DESC
	`, taskID)
	if err != nil {
		http.Error(w, "failed to query logs: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	logs := []LogResponse{}
	for rows.Next() {
		var l LogResponse
		var headersRaw []byte
		var responseBody *string
		var createdAt time.Time
		err := rows.Scan(
			&l.ID,
			&l.Attempt,
			&l.StatusCode,
			&l.ErrorMessage,
			&l.DurationMs,
			&headersRaw,
			&responseBody,
			&createdAt,
		)
		if err != nil {
			http.Error(w, "failed to scan log row: "+err.Error(), http.StatusInternalServerError)
			return
		}

		_ = json.Unmarshal(headersRaw, &l.ResponseHeaders)
		if responseBody != nil {
			l.ResponseBody = *responseBody
		}
		l.CreatedAt = createdAt.Format(time.RFC3339)

		logs = append(logs, l)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(logs)
}

// HandleRetryTask manually resets a failed/dead task to pending.
func (s *Server) HandleRetryTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	taskID := r.PathValue("id")
	if taskID == "" {
		http.Error(w, "task ID is required", http.StatusBadRequest)
		return
	}

	// Update DB to put task back into pending status
	res, err := s.db.ExecContext(r.Context(), `
		UPDATE notifications
		SET status = 'pending', retry_count = 0, next_retry_at = NOW(), updated_at = NOW()
		WHERE id = $1
	`, taskID)
	if err != nil {
		http.Error(w, "failed to reset task: "+err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"task_id": taskID,
		"status":  "pending",
		"message": "Task manually reset to pending for immediate delivery.",
	})
}
