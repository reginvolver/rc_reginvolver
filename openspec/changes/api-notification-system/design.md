## Context

企业内部多个业务系统（如订单、计费、CRM系统）在关键事件发生时，需要调用外部供应商的 HTTP(S) API（例如广告系统、CRM系统、库存系统）。
直接在业务系统中调用外部 API 存在以下问题：
1. **可靠性差**：网络抖动或供应商临时宕机会导致通知丢失，缺乏统一的重试策略。
2. **耦合度高**：业务系统请求被外部 API 的响应速度阻塞，影响核心业务吞吐量。
3. **缺乏监控与审计**：无法方便地追踪历史投递结果、响应状态码，以及手动重试死信任务。

因此，需要设计一个高可用的内部通用 API 通知网关 (RegInvolver)，提供“至少一次 (At-Least-Once)”的可靠投递和可视化运维支持。

## Goals / Non-Goals

**Goals:**
- 提供带内网静态 API Key 鉴权的 HTTP 接收端，实现任务持久化及 `202 Accepted` 立即响应。
- 基于 Go 协程池与 PostgreSQL `SKIP LOCKED` 锁机制，实现高并发、多实例水平扩展的安全任务提取与投递。
- 实现基于目标域名的 QPS 限流，当触发限流时采用非阻塞重调度方式，防止个别慢供应商阻塞全局工作协程池。
- 提供指数退避 + 随机抖动 (Jitter) 的自动重试策略。
- 提供基于 `go:embed` 的一体化网页管理后台，支持任务状态/元数据查询、审计日志查看及一键手动重新投递。

**Non-Goals:**
- **不需要关心返回值**：业务系统仅需确保请求可靠送达，本系统不向调用方返回三方 API 的返回数据。
- **不支持复杂的动态多租户鉴权/计费**：MVP 阶段仅支持基于环境变量配置的静态 API Key。
- **不支持通用 API 代理逻辑**：仅针对“通知投递（事件驱动的单向 HTTP 调用）”场景，不支持双向同步调用代理。

## Decisions

### 1. 开发语言：选择 Go (Golang)
- **Rationale**: Go 天然拥有高性能的网络 I/O 处理和极轻量的并发原语（Goroutines），特别适合处理高并发、网络密集型的 HTTP 转发。其静态编译、单二进制输出以及极低的内存开销，使部署与维护工作极为简捷。
- **Alternatives Considered**:
  - *Java/Spring Boot*: 依赖重，启动慢，内存消耗高，在容器化微型网关场景下性价比低。
  - *Python/Celery*: 并发模型较重，在纯网络 I/O 密集型任务下性能不占优势，且部署依赖较多。

### 2. 队列与持久化：选择 PostgreSQL `FOR UPDATE SKIP LOCKED`
- **Rationale**: 放弃专用的消息队列（如 RabbitMQ/Kafka），直接使用 PostgreSQL 表作为任务队列。
  - **ACID 保证**：接收端接收请求并保存至数据库的过程可以通过数据库事务确保绝对持久化。
  - **避免双写问题**：无需维护“写数据库再写消息队列”的一致性。
  - **高并发扩展**：利用 `FOR UPDATE SKIP LOCKED` 查询，多节点同时拉取队列时能够跳过已被加锁的行，完美避免了重复消费和死锁。
- **Alternatives Considered**:
  - *Redis Stream*: 吞吐极高，但需要引入 Redis 基础设施，且需解决 Redis 与 DB 双写一致性问题。对于 MVP 和大多数中低频可靠通知场景，DB Queue 的性能（~千级 QPS）已完全足够。
  - *SQLite*: 单文件，但不支持 `SKIP LOCKED`，且并发写性能较弱，无法满足后续多副本水平扩展要求。

### 3. 域名限流机制：内存限流 + 非阻塞重调度 (Non-blocking Rescheduling)
- **Rationale**: 为了避免某个被限流的域名占满 Worker 协程池，当调用 `rate.Limiter.Allow()` 发现令牌不足时，Worker 绝不调用 `Wait()` 阻塞，而是立即将任务的 `next_retry_at` 设置为 2 秒后并释放行锁。
- **Alternatives Considered**:
  - *阻塞等待 (Wait)*: 如果某域名限流严重，会导致大量 Goroutine 挂起，瞬间耗尽 Worker Pool，使其他完全不相关域名的通知任务得不到调度。

### 4. 前端集成：`go:embed` 嵌入单页面应用 (SPA)
- **Rationale**: 将编译后的 HTML/CSS/JS 直接以字节数组形式打包进 Go 的可执行文件中，发布时只需分发一个二进制文件，避免了配置外部 CDN、静态文件目录或 Nginx 转发的繁琐。

## Risks / Trade-offs

- **[Risk] 数据库表膨胀**
  - *Description*: 高频的投递、更新和重试操作会在 PostgreSQL 中产生大量死行（Dead Tuples），且日志表 `delivery_logs` 会迅速增长。
  - *Mitigation*: MVP 引入一个轻量级的自动清理任务（Cleanup Cron），每天定时删除 7 天前的已成功任务和审计日志，或者通过 `VACUUM` 维护 DB 健康度。
- **[Risk] 定时轮询的投递延迟**
  - *Description*: 若 Poller 每隔 1 秒拉取一次数据库，最坏情况下新写入的任务可能面临 1 秒的投递延迟。
  - *Mitigation*: 接收 API 写入 DB 后，可尝试向内部 Go Channel 投递一个“唤醒信号”，直接激活空闲的 Worker，结合 1 秒的兜底轮询，达到低延迟和高可靠的平衡。
