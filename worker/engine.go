package worker

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"rc_reginvolver/db"
)

type taskJob struct {
	task *Notification
	tx   *sql.Tx
}

type Engine struct {
	db        *db.DB
	poller    *Poller
	limiter   *DomainLimiter
	maxPool   int
	tasksChan chan *taskJob
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	client    *http.Client
}

func NewEngine(database *db.DB, maxPool int, qps float64, burst int) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	return &Engine{
		db:        database,
		poller:    NewPoller(database),
		limiter:   NewDomainLimiter(qps, burst),
		maxPool:   maxPool,
		tasksChan: make(chan *taskJob, maxPool),
		ctx:       ctx,
		cancel:    cancel,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (e *Engine) Start() {
	// Start workers
	for i := 0; i < e.maxPool; i++ {
		e.wg.Add(1)
		go e.workerLoop()
	}

	// Start dispatcher loop
	e.wg.Add(1)
	go e.dispatcherLoop()
}

func (e *Engine) Stop() {
	e.cancel()
	e.wg.Wait()
}

func (e *Engine) dispatcherLoop() {
	defer e.wg.Done()
	ticker := time.NewTicker(50 * time.Millisecond) // Poll frequently
	defer ticker.Stop()

	for {
		select {
		case <-e.ctx.Done():
			close(e.tasksChan)
			return
		case <-ticker.C:
			e.dispatchOne()
		}
	}
}

func (e *Engine) dispatchOne() {
	tx, err := e.db.BeginTx(e.ctx, nil)
	if err != nil {
		return
	}

	// Fetch 1 task
	tasks, err := e.poller.FetchTasks(e.ctx, tx, 1)
	if err != nil {
		tx.Rollback()
		return
	}
	if len(tasks) == 0 {
		tx.Rollback()
		return
	}
	task := tasks[0]

	// Parse host for rate limiting
	parsed, err := url.Parse(task.TargetURL)
	if err != nil {
		// Fail the task immediately if target_url is not parseable
		_, _ = tx.ExecContext(e.ctx, "UPDATE notifications SET status = 'failed', updated_at = NOW() WHERE id = $1", task.ID)
		tx.Commit()
		return
	}

	if !e.limiter.Allow(parsed.Host) {
		// Reschedule task (2 seconds later) and release lock
		_, _ = tx.ExecContext(e.ctx, `
			UPDATE notifications 
			SET next_retry_at = NOW() + INTERVAL '2 seconds',
			    updated_at = NOW()
			WHERE id = $1
		`, task.ID)
		tx.Commit()
		return
	}

	// Dispatch to workers
	job := &taskJob{
		task: task,
		tx:   tx,
	}

	select {
	case <-e.ctx.Done():
		tx.Rollback()
		return
	case e.tasksChan <- job:
		// Worker took ownership of job.tx and will commit/rollback
	}
}

func (e *Engine) workerLoop() {
	defer e.wg.Done()
	for {
		select {
		case <-e.ctx.Done():
			return
		case job, ok := <-e.tasksChan:
			if !ok {
				return
			}
			e.executeJob(job)
		}
	}
}

func (e *Engine) executeJob(job *taskJob) {
	defer job.tx.Rollback() // safety rollback

	start := time.Now()
	respCode, errMsg, respHeaders, respBody, err := e.deliverHTTP(job.task)
	duration := time.Since(start)

	var newStatus string
	var nextRetryAt time.Time
	var isRetry bool

	if err == nil && respCode >= 200 && respCode < 300 {
		newStatus = "success"
	} else {
		if job.task.RetryCount < job.task.MaxRetries {
			isRetry = true
			newStatus = "retrying"
			// Use our backoff utility (will implement in retry.go)
			nextRetryAt = time.Now().Add(CalculateBackoff(job.task.RetryCount))
		} else {
			newStatus = "failed"
		}
	}

	// Update notification status
	if isRetry {
		_, err = job.tx.ExecContext(e.ctx, `
			UPDATE notifications 
			SET status = $1, retry_count = retry_count + 1, next_retry_at = $2, updated_at = NOW()
			WHERE id = $3
		`, newStatus, nextRetryAt, job.task.ID)
	} else {
		_, err = job.tx.ExecContext(e.ctx, `
			UPDATE notifications 
			SET status = $1, updated_at = NOW()
			WHERE id = $2
		`, newStatus, job.task.ID)
	}

	if err != nil {
		log.Printf("failed to update status: %v", err)
		return
	}

	// Log attempt
	var headersJSON []byte
	if len(respHeaders) > 0 {
		headersJSON, _ = json.Marshal(respHeaders)
	} else {
		headersJSON = []byte("{}")
	}

	if len(respBody) > 2048 {
		respBody = respBody[:2048]
	}

	var sqlCode sql.NullInt32
	if respCode > 0 {
		sqlCode = sql.NullInt32{Int32: int32(respCode), Valid: true}
	}

	var sqlErr sql.NullString
	if errMsg != "" {
		sqlErr = sql.NullString{String: errMsg, Valid: true}
	}

	_, err = job.tx.ExecContext(e.ctx, `
		INSERT INTO delivery_logs (notification_id, attempt, status_code, error_message, duration_ms, response_headers, response_body)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, job.task.ID, job.task.RetryCount+1, sqlCode, sqlErr, int(duration.Milliseconds()), headersJSON, respBody)

	if err != nil {
		log.Printf("failed to write audit log: %v", err)
		return
	}

	_ = job.tx.Commit()
}

func (e *Engine) deliverHTTP(task *Notification) (int, string, map[string]string, string, error) {
	var headers map[string]string
	if task.Headers != "" {
		_ = json.Unmarshal([]byte(task.Headers), &headers)
	}

	req, err := http.NewRequestWithContext(e.ctx, task.Method, task.TargetURL, bytes.NewBufferString(task.Body))
	if err != nil {
		return 0, err.Error(), nil, "", err
	}

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return 0, err.Error(), nil, "", err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	bodyStr := string(bodyBytes)

	respHeaders := make(map[string]string)
	for k, v := range resp.Header {
		if len(v) > 0 {
			respHeaders[k] = v[0]
		}
	}

	return resp.StatusCode, "", respHeaders, bodyStr, nil
}
