# ui-notification-dashboard Specification

## Purpose
TBD - created by archiving change api-notification-system. Update Purpose after archive.
## Requirements
### Requirement: Dashboard Embedded Assets
The system SHALL serve a web-based administration console (Dashboard) from the same Go binary.
All HTML, CSS, JavaScript, and asset files MUST be compiled directly into the Go executable using `go:embed` to enable single-file deployment without external network/CDN dependencies.

#### Scenario: Accessing Dashboard Offline
- **WHEN** a user navigates to `/dashboard` on the server in a network-isolated environment
- **THEN** the browser successfully renders the dashboard UI including styles and scripts without making external network calls

### Requirement: Task History and Search View
The Dashboard SHALL display a paginated list of notification tasks from the database.
The UI SHALL provide controls to filter tasks by their status (`pending`, `retrying`, `success`, `failed`) and a search input to locate tasks by `target_url` or by querying keys/values inside the `metadata` JSONB field.

#### Scenario: Filter Tasks by Status
- **WHEN** a user selects the "Failed" status filter in the UI
- **THEN** the table displays only tasks with `status = 'failed'`

#### Scenario: Search by Metadata Key
- **WHEN** a user enters an order ID in the search input matching a key/value inside the metadata (e.g. `order_id: ord_123`)
- **THEN** the table filters to show only notifications containing that metadata pair

### Requirement: Task Details and Timeline
The Dashboard SHALL display the detailed payload (URL, headers, body, metadata) of a selected task, alongside a chronological timeline of all delivery attempts.
The timeline MUST retrieve records from `delivery_logs` and show the timestamp, attempt number, duration, HTTP status code, response content, and any network error messages.

#### Scenario: View Task Audit History
- **WHEN** a user clicks on a task row in the history list
- **THEN** a details modal opens showing the raw request body, metadata, and a list of all 3 previous attempts with status codes (e.g., 503, 503, 200) and response times

### Requirement: Manual Retry Action
The Dashboard SHALL expose a manual retry action for tasks whose status is `failed`.
Upon triggering the action, the server SHALL update the task's database record to `status = 'pending'`, reset `retry_count = 0`, and set `next_retry_at = NOW()`.

#### Scenario: Manually Retrying a Dead Letter Task
- **WHEN** a user clicks the "Retry Now" button for a task in the `failed` status
- **THEN** the system updates the database record to `pending`, and the background worker executes the HTTP request on its next poll cycle

