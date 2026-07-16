# api-notification-delivery Specification

## Purpose
TBD - created by archiving change api-notification-system. Update Purpose after archive.
## Requirements
### Requirement: Ingestion API Endpoint
The system SHALL expose an HTTP POST endpoint at `/api/v1/deliver` that accepts JSON requests containing notification delivery details (`target_url`, `method`, `headers`, `body`, `metadata`, `max_retries`).
The endpoint MUST authenticate requests using a static API Key passed in the `X-API-Key` header.
Upon successful authentication, validation, and database ingestion, the endpoint MUST immediately return an HTTP status code `202 Accepted` with the generated task ID, without blocking for the actual HTTP delivery.

#### Scenario: Valid Request Accepted
- **WHEN** a client sends a POST request to `/api/v1/deliver` with a valid `X-API-Key` header and correct JSON payload containing `target_url` and `body`
- **THEN** the system returns `202 Accepted` with a JSON payload containing `task_id` and `status` set to "pending"

#### Scenario: Unauthorized Request Rejected
- **WHEN** a client sends a request to `/api/v1/deliver` with a missing or incorrect `X-API-Key` header
- **THEN** the system returns `401 Unauthorized`

#### Scenario: Invalid Request Payload Rejected
- **WHEN** a client sends a request to `/api/v1/deliver` with a valid API key but missing `target_url` or unsupported HTTP method
- **THEN** the system returns `400 Bad Request`

### Requirement: Parallel Worker Delivery
The system SHALL run a background worker engine with a bounded worker pool (maximum concurrent goroutines) that polls the database for tasks ready for delivery (status is `pending` or `retrying` and `next_retry_at <= NOW()`).
The background engine MUST support multiple concurrent worker processes/instances using PostgreSQL `FOR UPDATE SKIP LOCKED` row locking to ensure each task is processed by at most one worker thread.

#### Scenario: Task Picked Up and Delivered Successfully
- **WHEN** a task is in `pending` status with `next_retry_at` in the past, and a worker is free
- **THEN** the worker acquires a database row lock, makes the HTTP call to the target URL, receives a `2xx` response, marks the task status as `success`, and commits the transaction

#### Scenario: Concurrent Workers Do Not Duplicate Delivery
- **WHEN** two worker instances poll the database at the same time for the same pending tasks
- **THEN** PostgreSQL row-locking ensures they fetch disjoint sets of tasks, preventing any single task from being run concurrently by both workers

### Requirement: Host Rate Limiting
The system SHALL limit the rate of outgoing requests to any specific host (target domain) using a token bucket rate limiter to protect external systems from traffic spikes.
If a host's rate limit is exceeded, the worker MUST NOT block the goroutine pool; it SHALL immediately release the database lock and reschedule the task to a future time (`next_retry_at` updated to `now + delay`).

#### Scenario: Rate Limit Triggered and Task Rescheduled
- **WHEN** a worker attempts to process a task but the token bucket for its target domain has no tokens available
- **THEN** the worker does not make the HTTP call, does not block, updates the task's `next_retry_at` to 2 seconds in the future, and releases the database lock

### Requirement: Exponential Backoff Retry and DLQ
The system SHALL automatically retry failed notification attempts (due to network errors or non-2xx responses).
The retry interval MUST be calculated using an exponential backoff formula with random jitter (20% range) to prevent thundering herd behavior.
If a task's retry count reaches its configured `max_retries` limit, the system SHALL update its status to `failed` and stop automatic scheduling.

#### Scenario: First Delivery Failure Retries with Backoff
- **WHEN** a task's first delivery attempt fails with a connection timeout or 503 status code
- **THEN** the system increments the `retry_count` to 1, sets the status to `retrying`, and schedules the next attempt (`next_retry_at`) to approximately 5 seconds in the future (plus/minus jitter)

#### Scenario: Max Retries Exceeded Moves to Failed
- **WHEN** a task with `max_retries` set to 5 fails its 5th retry attempt (total 6 attempts)
- **THEN** the system updates the task status to `failed` and schedules no further attempts

### Requirement: Delivery Audit Logging
The system SHALL write a record to the `delivery_logs` table for every HTTP delivery attempt.
The log record MUST contain the timestamp, connection/response duration, HTTP status code (or NULL on network error), error message, and response headers/body (truncated to a maximum size to prevent table bloat).

#### Scenario: Log Created After Attempt
- **WHEN** a worker completes an HTTP delivery attempt (whether it succeeds or fails)
- **THEN** an entry is created in the `delivery_logs` table linked to the corresponding notification task, containing duration and status code

