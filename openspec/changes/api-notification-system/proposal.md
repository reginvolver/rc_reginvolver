## Why

企业内部多个业务系统在关键事件发生时，需要可靠地向外部供应商投递 HTTP(S) 通知。目前的通知流程缺乏统一的管理和可靠性保证（如网络超时、目标不可用时的自动重试），且开发人员难以排查失败投递的具体原因。
此项改动旨在实现一个通用的内部 API 通知网关 (RegInvolver)，集中处理对外的 HTTP 通知请求，提供“至少一次”的投递保障、指数退避重试、域名限流保护以及直观的可视化管理后台，以提高企业系统间协作的鲁棒性。

## What Changes

- **API 接收端 (Ingestion API)**：引入带有静态 API Key 鉴权的 `/api/v1/deliver` 接口，支持接收包含 `target_url`, `method`, `headers`, `body`, `metadata` 以及可选 `max_retries` 的通知请求，并在持久化后立即返回 `202 Accepted`。
- **异步调度与投递引擎 (Worker Engine)**：引入后台 Worker 轮询与并发协程池。使用 `SKIP LOCKED` 行锁确保多节点并发消费数据库表；结合内存 Token Bucket 实现非阻塞式目标域名限流；结合随机抖动的指数退避机制实现智能重试。
- **审计与日志记录 (Audit Logs)**：持久化每次 HTTP 投递的历次尝试详情（状态码、响应耗时、响应体、错误信息等）。
- **管理后台 (Dashboard)**：内嵌轻量级 Dashboard 页面，支持搜索过滤任务状态、查阅时间线日志，以及对死信状态 (FAILED) 任务一键手动重新投递。

## Capabilities

### New Capabilities

- `api-notification-delivery`: 实现对业务系统的 API 接入校验，确保通知请求被安全、有序地接收、限流和可靠投递至外部，满足“至少一次投递”语义。
- `ui-notification-dashboard`: 实现网页控制台，为开发和运维人员提供通知历史查询、投递详情审计以及死信任务的手动重新激活。

### Modified Capabilities

*(None)*

## Impact

- **新增服务与依赖**：基于 Go (Golang) 的网关进程，依赖 PostgreSQL 作为唯一的任务队列与数据存储层。
- **API 层面**：增加内网鉴权的 API 请求接口。
- **系统集成**：业务系统从直连外部三方 API，改为异步调用本服务的 Ingestion 接口。
