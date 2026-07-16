-- 确保 UUID 扩展可用
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- 创建通知任务主表
CREATE TABLE IF NOT EXISTS notifications (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    target_url TEXT NOT NULL,
    method VARCHAR(10) NOT NULL DEFAULT 'POST',
    headers JSONB NOT NULL DEFAULT '{}'::jsonb,
    body TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    retry_count INT NOT NULL DEFAULT 0,
    max_retries INT NOT NULL DEFAULT 5,
    next_retry_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 为轮询调度创建部分索引，优化检索效率
CREATE INDEX IF NOT EXISTS idx_notifications_polling ON notifications (next_retry_at) 
WHERE status IN ('pending', 'retrying');

-- 创建投递审计日志表
CREATE TABLE IF NOT EXISTS delivery_logs (
    id BIGSERIAL PRIMARY KEY,
    notification_id UUID NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    attempt INT NOT NULL,
    status_code INT,
    error_message TEXT,
    duration_ms INT NOT NULL,
    response_headers JSONB DEFAULT '{}'::jsonb,
    response_body TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 为外键创建索引
CREATE INDEX IF NOT EXISTS idx_delivery_logs_notif_id ON delivery_logs (notification_id);
