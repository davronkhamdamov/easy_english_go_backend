-- Easy English Platform Database Initialization Script
-- Initializes extensions, schemas, and core tables for Go Backend and Django Backend

-- 1. PostgreSQL Extensions
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- Enable PostGIS if available (supported in postgis/postgis image)
DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS "postgis";
EXCEPTION
    WHEN OTHERS THEN
        RAISE NOTICE 'postgis extension skipped or not available: %', SQLERRM;
END $$;

-- 2. Go Backend Identity & Authentication Schema
CREATE TABLE IF NOT EXISTS users (
    id VARCHAR(64) PRIMARY KEY,
    email VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    full_name VARCHAR(255) NOT NULL,
    bio TEXT NOT NULL DEFAULT '',
    avatar_url VARCHAR(512) NOT NULL DEFAULT '',
    role VARCHAR(50) NOT NULL DEFAULT 'student',
    status VARCHAR(50) NOT NULL DEFAULT 'active',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_login_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);
CREATE INDEX IF NOT EXISTS idx_users_role ON users(role);

CREATE TABLE IF NOT EXISTS user_sessions (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_token VARCHAR(512) NOT NULL UNIQUE,
    user_agent TEXT NOT NULL DEFAULT '',
    client_ip VARCHAR(45) NOT NULL DEFAULT '',
    is_revoked BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_user_sessions_refresh_token ON user_sessions(refresh_token);
CREATE INDEX IF NOT EXISTS idx_user_sessions_user_id ON user_sessions(user_id);

-- 3. Go Backend Notifications Infrastructure Schema
CREATE TABLE IF NOT EXISTS device_token_registrations (
    user_id VARCHAR(64) NOT NULL,
    device_token VARCHAR(512) NOT NULL,
    platform VARCHAR(50) NOT NULL DEFAULT 'android',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, device_token)
);

CREATE INDEX IF NOT EXISTS idx_device_tokens_user_id ON device_token_registrations(user_id);

CREATE TABLE IF NOT EXISTS notifications (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    type VARCHAR(50) NOT NULL DEFAULT 'push',
    recipient VARCHAR(255) NOT NULL,
    title VARCHAR(255) NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    status VARCHAR(50) NOT NULL DEFAULT 'pending',
    sent_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notifications_user_id ON notifications(user_id);
CREATE INDEX IF NOT EXISTS idx_notifications_status ON notifications(status);

CREATE TABLE IF NOT EXISTS notification_job_tasks (
    id VARCHAR(64) PRIMARY KEY,
    queue VARCHAR(64) NOT NULL DEFAULT 'default',
    type VARCHAR(50) NOT NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'pending',
    priority INT NOT NULL DEFAULT 0,
    retry_count INT NOT NULL DEFAULT 0,
    max_retries INT NOT NULL DEFAULT 3,
    last_error TEXT NOT NULL DEFAULT '',
    execute_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notification_tasks_status ON notification_job_tasks(status);

-- 4. Initial Seed Data (Default Admin and Test Student)
-- Password for demo accounts is 'password123'
INSERT INTO users (id, email, password_hash, full_name, bio, role, status, is_active)
VALUES 
    ('usr_seed_admin_001', 'admin@easyenglish.local', '$2a$10$7Z2vG09v4zWwQpTzFm9uDe1uTj5cKg1v6w2l9Xy5p6q7r8s9t0u1v', 'Platform Admin', 'System Administrator', 'admin', 'active', TRUE),
    ('usr_seed_student_001', 'student@easyenglish.local', '$2a$10$7Z2vG09v4zWwQpTzFm9uDe1uTj5cKg1v6w2l9Xy5p6q7r8s9t0u1v', 'Demo Student', 'IELTS Candidate', 'student', 'active', TRUE)
ON CONFLICT (email) DO NOTHING;
