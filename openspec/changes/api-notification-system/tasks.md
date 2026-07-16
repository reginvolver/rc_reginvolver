## 1. 项目初始化与数据库环境搭建

- [x] 1.1 初始化 Go 模块 (go mod init) 并安装 postgres 驱动以及 rate 限流相关库
- [x] 1.2 创建 SQL 迁移脚本，定义 `notifications` 表、`delivery_logs` 表和对应的高效索引
- [x] 1.3 编写数据库连接初始化逻辑，配置连接池参数，并实现服务启动时的 DB Ping 探测

## 2. Ingestion API 与鉴权实现

- [x] 2.1 编写 Ingestion API HTTP 处理函数，支持接收并校验投递参数 (`target_url`, `method`, `headers`, `body`, `metadata`, `max_retries`)
- [x] 2.2 实现静态 API Key 拦截器/中间件，支持从环境变量读取配置并验证 `X-API-Key` 头
- [x] 2.3 编写数据库写入逻辑，将合法请求存入数据库并立即向客户端返回 `202 Accepted`

## 3. 后台 Worker 调度引擎与重试机制

- [x] 3.1 编写 Poller 逻辑，实现每秒轮询一次数据库，使用 `FOR UPDATE SKIP LOCKED` 捞取满足条件的待处理行
- [x] 3.2 基于 `golang.org/x/time/rate` 实现并发安全的全局域名（Host）速率限流管理器
- [x] 3.3 实现基于 Golang Buffered Channel 的有界 Worker 协程池，并将 Poller 捞取的任务投递至协程池
- [x] 3.4 编写带抖动 (Jitter) 的指数退避计算函数
- [x] 3.5 编写 HTTP 投递客户端，执行请求并在失败时更新重试状态及计算 `next_retry_at`
- [x] 3.6 编写投递审计日志（Audit Log）写入逻辑，将每次 HTTP 尝试详情写入 `delivery_logs` 表

## 4. UI Dashboard 管理后台实现

- [x] 4.1 编写 Dashboard API 接口，实现带分页的任务列表查询（支持按状态过滤、按 target_url 或 metadata 内的键值检索）
- [x] 4.2 编写任务审计详情与时间线接口，支持根据 task_id 级联查询历次尝试日志
- [x] 4.3 编写手动重试 API `POST /api/v1/tasks/:id/retry`，用于重置死信任务状态为 `pending`
- [x] 4.4 开发精美的 Dashboard HTML/CSS/JS 单页面应用 (SPA)，呈现状态概览、任务列表和详情时间线
- [x] 4.5 使用 `go:embed` 将前端静态资源打包并挂载至 Go 的 HTTP 路由中

## 5. 验证与整理

- [ ] 5.1 编写关于指数退避和域名限流逻辑的单元测试
- [ ] 5.2 编写端到端 (E2E) 集成测试，模拟业务请求接入、队列消费、重试及状态流转的完整闭环
- [ ] 5.3 编写 Docker-Compose 配置文件和项目的 README/设计文档，整理 AI 使用说明
