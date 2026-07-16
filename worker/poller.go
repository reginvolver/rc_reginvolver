package worker

import (
	"context"
	"database/sql"

	"rc_reginvolver/db"
)

type Notification struct {
	ID         string
	TargetURL  string
	Method     string
	Headers    string
	Body       string
	Metadata   string
	Status     string
	RetryCount int
	MaxRetries int
}

type Poller struct {
	db *db.DB
}

func NewPoller(database *db.DB) *Poller {
	return &Poller{db: database}
}

// FetchTasks retrieves up to `limit` tasks that are ready for delivery,
// locking the rows using SKIP LOCKED so other workers do not process them.
func (p *Poller) FetchTasks(ctx context.Context, tx *sql.Tx, limit int) ([]*Notification, error) {
	query := `
		SELECT id, target_url, method, headers, COALESCE(body, ''), metadata, status, retry_count, max_retries
		FROM notifications
		WHERE status IN ('pending', 'retrying')
		  AND next_retry_at <= NOW()
		ORDER BY next_retry_at ASC
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`

	rows, err := tx.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []*Notification
	for rows.Next() {
		var n Notification
		var headersRaw, metadataRaw []byte
		err := rows.Scan(
			&n.ID,
			&n.TargetURL,
			&n.Method,
			&headersRaw,
			&n.Body,
			&metadataRaw,
			&n.Status,
			&n.RetryCount,
			&n.MaxRetries,
		)
		if err != nil {
			return nil, err
		}
		n.Headers = string(headersRaw)
		n.Metadata = string(metadataRaw)
		tasks = append(tasks, &n)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tasks, nil
}
