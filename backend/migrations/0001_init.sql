-- ForkCraft Initial Schema (aligned with PRD Section 3.6)
-- PostgreSQL 16+

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. 用户与余额表
CREATE TABLE users (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email            VARCHAR(255) UNIQUE,
  phone            VARCHAR(32) UNIQUE,
  nickname         VARCHAR(64) NOT NULL,
  avatar_url       TEXT,
  credit_balance   INTEGER NOT NULL DEFAULT 200, -- 100积分 = ¥1.00, 注册送200积分
  invite_code_used VARCHAR(32),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. 作品项目表 (itch.io 页面 + Git Repo)
CREATE TABLE projects (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_id         UUID NOT NULL REFERENCES users(id),
  forked_from_id   UUID REFERENCES projects(id), -- 社区 Fork 溯源图谱
  slug             VARCHAR(128) UNIQUE NOT NULL, -- SEO 友好短链
  title            VARCHAR(200) NOT NULL,
  summary          TEXT,                         -- SEO description & 社媒卡片摘要
  category         VARCHAR(32) NOT NULL,         -- 'html_app' | 'doc_report' | 'image_gallery'
  visibility       VARCHAR(16) NOT NULL DEFAULT 'private', -- 'private' | 'unlisted' | 'public'
  audit_status     VARCHAR(16) NOT NULL DEFAULT 'pending', -- 'pending' | 'approved' | 'rejected'
  is_verified      BOOLEAN NOT NULL DEFAULT FALSE, -- 是否含 >=2 模型实跑对比(推荐门槛)
  cover_image_url  TEXT,                         -- 社媒分享 OG Cover
  default_node_id  UUID,
  view_count       INTEGER NOT NULL DEFAULT 0,
  fork_count       INTEGER NOT NULL DEFAULT 0,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_projects_owner ON projects(owner_id);
CREATE INDEX idx_projects_public_explore ON projects(visibility, audit_status, is_verified, updated_at DESC);

-- 3. 对话分叉树节点表 (UCAS DAG 核心表，Go 中直接用 WITH RECURSIVE 查询路径)
CREATE TABLE conversation_nodes (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  parent_id        UUID REFERENCES conversation_nodes(id),
  branch_label     VARCHAR(64) NOT NULL DEFAULT 'main',
  role             VARCHAR(16) NOT NULL, -- 'system' | 'user' | 'assistant'
  content          TEXT NOT NULL,
  reasoning        TEXT,                 -- 深度思考思维链 (如 DeepSeek-R1)
  model_provider   VARCHAR(64),          -- 'siliconflow' | 'aliyun_bailian' | 'volcengine' | 'byok'
  model_name       VARCHAR(128),
  model_filing_no  VARCHAR(128),         -- 上游已备案大模型官方备案号(前台公示)
  token_in         INTEGER DEFAULT 0,
  token_out        INTEGER DEFAULT 0,
  cost_credits     INTEGER DEFAULT 0,
  est_cost_cny     NUMERIC(10, 6) DEFAULT 0,
  ttft_ms          INTEGER,
  latency_ms       INTEGER,
  eval_scores      JSONB,                -- LLM-as-a-Judge 5维评分与评语
  artifact_id      UUID,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_nodes_project ON conversation_nodes(project_id, parent_id);

-- 4. 多模态产物快照表
CREATE TABLE artifacts (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  artifact_type    VARCHAR(32) NOT NULL, -- 'html' | 'svg' | 'mermaid' | 'markdown' | 'image'
  title            VARCHAR(200),
  source_code      TEXT,                 -- 单文件 <= 512KB
  oss_url          TEXT,
  meta             JSONB,
  safety_checked   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_artifacts_project ON artifacts(project_id);

-- 5. 原子化积分账本与卡密核销表 (Go 事务 SELECT ... FOR UPDATE 防并发透支)
CREATE TABLE credit_ledger (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id          UUID NOT NULL REFERENCES users(id),
  delta            INTEGER NOT NULL,
  balance_after    INTEGER NOT NULL,
  reason           VARCHAR(64) NOT NULL, -- 'signup_bonus' | 'redeem_code' | 'replay_run' | 'opt_compress'
  ref_id           VARCHAR(128),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_credit_ledger_user ON credit_ledger(user_id, created_at DESC);

CREATE TABLE redeem_codes (
  code_hash        VARCHAR(64) PRIMARY KEY,
  credits          INTEGER NOT NULL,
  batch_tag        VARCHAR(64),
  used_by          UUID REFERENCES users(id),
  used_at          TIMESTAMPTZ,
  expires_at       TIMESTAMPTZ
);
