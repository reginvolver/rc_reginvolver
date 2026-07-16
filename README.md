# RegInvolver API 通知网关 (API Notification Gateway)

`RegInvolver` 是一个专为企业内部多系统设计的高可用、可靠的 API 通知与重试网关服务。它接收各个业务系统的 HTTP(S) 通知请求，并确保至少一次（At-Least-Once）安全投递到对应的第三方外部供应商端点。

---

## 📖 对问题的理解

在微服务及企业应用整合实践中，业务系统（如订单、计费、CRM系统）常常需要向外部系统（如广告平台、外部库存系统、第三方支付系统）推送关键通知。直接调用外部 API 面临以下几个痛点：
1. **网络不可靠**：网络超时、三方服务器短暂宕机都会导致数据推送丢失，缺乏统一持久化队列和智能重试策略。
2. **三方限流敏感度高**：外部系统普遍有严格的 QPS 限制，若业务系统并发突发暴涨打爆外部 API，会导致 IP 封禁或连续报错。
3. **系统耦合高**：同步等待外部 API 的响应，严重阻塞核心业务系统的业务流程，降低核心事务吞吐量。
4. **可观测性缺失**：排查投递失败非常棘手，难以回溯某次通知的实际请求载荷与三方返回日志。

本系统旨在通过 **异步化解耦**、**ACID 事务型队列（Outbox）**、**域名级非阻塞限流** 以及 **指数退避重试** 来提供高可靠、低成本的工业级通信保障。

---

## 🏗️ 整体架构与核心设计

```
                    ┌────────────────────────┐
                    │  业务系统 (Clients)   │
                    └───────────┬────────────┘
                                │ (HTTP POST + X-API-Key)
                                ▼
                    ┌────────────────────────┐
                    │      API Ingest        │ (Go Fiber/Standard Server)
                    └───────────┬────────────┘
                                │ ( ACID 事务写入 )
                                ▼
                    ┌────────────────────────┐
                    │     PostgreSQL DB      │ (持久化与队列)
                    └───────────┬────────────┘
                                │ (FOR UPDATE SKIP LOCKED)
                                ▼
                    ┌────────────────────────┐
                    │    Worker Dispatcher   │ (协程池 + Host 限流)
                    └───────────┬────────────┘
                                │ ( 并发投递 )
                                ▼
                    ┌────────────────────────┐
                    │   三方外部供应商 API    │
                    └────────────────────────┘
```

### 1. 核心设计机制
* **投递语义：至少一次 (At-Least-Once)**。系统利用数据库表作为本地发件箱 (Outbox)，只有在接收到外部 API 2xx 响应码后，才在事务中标记为 `success`，并在极端的网络或宕机异常下触发指数重试，去重由外部供应商进行。
* **事务型队列 (Transactional DB Queue)**：没有引入重量级的专用 MQ (如 Kafka / RabbitMQ)，直接利用 PostgreSQL 的行锁机制：
  ```sql
  SELECT ... FROM notifications 
  WHERE status IN ('pending', 'retrying') AND next_retry_at <= NOW()
  ORDER BY next_retry_at ASC LIMIT 1
  FOR UPDATE SKIP LOCKED;
  ```
  该机制完美支持了多服务节点/实例的横向扩展，`SKIP LOCKED` 确保多实例并发捞取时互不产生死锁或重复分配。
* **隔离限流 (Domain Rate Limiting)**：基于 `golang.org/x/time/rate` 令牌桶算法，在内存中进行目标域名级 (Host) 并发管理。触发限流时采用**非阻塞重调度（Allow 失败即释放行锁并将 next_retry_at 延后）**，而非阻塞挂起工作协程，从而防止单域名堵塞打满全局 Worker 池。
* **指数退避与随机抖动 (Exponential Backoff with Jitter)**：
  $$\text{backoff} = \min(5\text{s} \times 2^{\text{retry}}, 12\text{h}) \pm 20\%\text{随机抖动}$$
  有效拉开重试时间轴，避免对外部 API 造成Thundering Herd（惊群雪崩）效应。
* **内嵌网页控制台 (Embedded Dashboard)**：使用 Go 的 `go:embed` 将包含深色/磨砂玻璃风格的前端单页面应用 (SPA) 直接打包入二进制文件。支持按状态过滤、按 target_url 或 metadata 内的键值 (如 `order_id`) 检索，并提供死信任务一键手动重试。

---

## 🛠️ 关键工程决策与取舍说明

### 1. 为什么不用 RabbitMQ/Kafka，而用 PostgreSQL 作为队列？
* **优势**：
  1. **零运维成本**：企业系统中基本都存在数据库，无需额外拉起、维护消息队列集群。
  2. **绝对一致性 (ACID)**：在 API 接收阶段，任务直接写入 DB。未来如果网关需要和业务 DB 合并，可以完美支持 Transactional Outbox 模式，彻底消除分布式双写不一致。
  3. **可观测性极佳**：通过 SQL 直接查询任务或死信，Dashboard 直接基于 DB 进行开发，排查与运维体验极佳。
* **取舍**：PostgreSQL 的行锁和高频更新在高并发（如 10k+ QPS）时会带来表膨胀（Dead Tuples）和 CPU 开销。本系统定位于微服务间的**可靠集成通知**，并发处于中低频（几百到几千 QPS），DB 方案表现极佳且开发效率最高，符合 **YAGNI 原则**。

### 2. 为什么限流管理器采用“非阻塞重调度”？
* **优势**：如果某个供应商的 API 宕机或被限流，在阻塞式设计中，大量的 goroutine 会因为等待令牌而阻塞 (Wait)。这会迅速耗尽我们的有界协程池，从而导致发往正常供应商的通知也被积压。非阻塞设计 (`Allow() == false` 立即延后任务并释放 DB Row 锁) 实现了极佳的供应商调用隔离，保障了其他健康通道的吞吐量。

### 3. 一体化部署：选择 `go:embed` 
* **优势**：将前后端打包进一个纯 Go 编写的单二进制可执行文件中，不依赖 CDN，不依赖外部 Nginx，通过 Docker-compose 或二进制即可一键拉起部署，极其清爽。

---

## 🤖 AI 使用说明

本作业在 AI（Google DeepMind 团队研发的 coding 智能体 Antigravity）的辅助下，通过 **TDD（测试驱动开发）** 规范进行了系统架构的设计、编码实现与 E2E 验证。

### 1. AI 在哪些关键地方提供了帮助？
* **方案与算法设计**：AI 帮助推演了带有随机抖动 (Jitter) 的指数退避函数（`worker/retry.go`）及域名令牌桶限流算法。
* **并发模型的构建**：AI 指出了在 Go 协程池中“事务不应在 Dispatcher 统一开启又跨协程共享”的缺陷，并给出了“Dispatcher 独立获取行锁并向下文协程分发 `taskJob` 控制权”的并发架构。
* **单元测试与集成测试构建**：AI 提供了完整的测试驱动验证方案，编写了 `db_test.go`, `poller_test.go`, `limiter_test.go`, `retry_test.go`, `dashboard_test.go` 和 `e2e_test.go`，全面覆盖了从网络故障、DB 锁竞争到手动重试的全链路行为。

### 2. AI 给出过哪些你没有采纳的建议？
* **建议使用 Redis Stream 作为消息队列**：AI 在一开始推荐了双轨制方案（PostgreSQL 存储历史 + Redis 做高吞吐队列）。考虑到这是一个 MVP 项目，且通知网关核心要求是“绝对不可丢失（强一致性）”，引入 Redis 会带来双写一致性维护开销，因此被否决，转而采用纯 DB-based Queue 的 `SKIP LOCKED` 方案。
* **建议在网关内提供复杂的 OAuth2/RBAC 租户权限体系**：AI 提出在 Dashboard 页面管理多租户 API Key，被否决。本系统是内部通用网关，开发效率和简捷至上，静态的环境变量 `X-API-Key` 校验完全满足防呆需求。
* **建议使用 Mock 框架进行 HTTP 测试**：被否决。AI 倾向于对 HTTP 发送器做 Interface 隔离和 Mock 测试。我坚持使用 `httptest.NewServer` 搭建真实的本地 HTTP 服务器，这更真实地验证了网络连接、响应读写以及连接池的表现。

### 3. 哪些关键决策是你自己做出的，以及原因？
* **使用 `COALESCE` 解决 nullable 字段 scan 问题**：在 E2E 测试中，发现 body 字段在 DB 中为 NULL 时，Go 进行 scan 容易报错。我决定在 SQL 检索层使用 `COALESCE(body, '')` 来进行默认值映射，使 Go 的结构体定义和代码非常清爽，不需要满篇定义 pointer/sql.NullString。
* **在 Dashboard 上只支持“原封不动重新投递”**：AI 曾提议在 UI 上提供 payload 修改框以方便调试，我否定了该做法。通知网关的职责仅是“通信保障”，业务数据应在源头保证正确性。允许在网关层面直接篡改 HTTP 报文会引入极大的合规和安全性风险，也破坏了微服务架构下的单一数据源（Single Source of Truth）原则。

---

## 🚀 快速开始

### 运行单元测试与集成测试 (TDD 验证)
确保你安装了 Go 1.22+，并且本地运行着 PostgreSQL（或者直接通过 `docker-compose` 拉起开发库）：
```bash
# 运行全部测试（包含数据库迁移、限流器、退避算法、Dashboard及全链路E2E测试）
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable" go test -v ./...
```

### 使用 Docker-Compose 一键启动服务
在项目根目录下执行：
```bash
docker-compose up --build
```
启动后：
* **Ingestion API 端点**：`http://localhost:8080/api/v1/deliver` (需要 Header: `X-API-Key: my-super-secret-api-key`)
* **网页管理后台 Dashboard**：`http://localhost:8080/dashboard/` (默认输入 API Key `my-super-secret-api-key` 即可查看投递大盘)
