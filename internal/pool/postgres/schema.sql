-- 账号池的窄账号表(Postgres 版)。
--
-- ⚠️ **与 SQLite 版逐列同名同义** —— 两套实现的差别只在方言。
-- ⚠️ **时间列是 BIGINT(UNIX 秒)** —— 与 SQLite 侧同一个口径,
--   不用 TIMESTAMPTZ(两套实现的时间口径必须一致,否则同一套用例跑两个实现会失真)。
-- ⚠️ **id 用 IDENTITY** —— Postgres 的 INTEGER 是 32 位,一律 BIGINT。
--   ⚠️ IDENTITY 与 SQLite 的 AUTOINCREMENT 有一个差别:
--      IDENTITY 默认**可能复用**被删掉的行的 id(SQLite 的 AUTOINCREMENT 不复用)。
--      本卡接受这个差别(账号只增不删),但**写在这里**别让后人当成 bug。
CREATE TABLE IF NOT EXISTS accounts (
  id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email             TEXT    NOT NULL UNIQUE,
  access_token      TEXT,
  refresh_token     TEXT,
  status            TEXT    NOT NULL,
  status_until      BIGINT,
  fingerprint_id    INTEGER NOT NULL,
  device_id         TEXT    NOT NULL UNIQUE,
  session_id        TEXT    UNIQUE,
  image_remaining   INTEGER,
  image_reset_at    BIGINT,
  quota_checked_at  BIGINT,
  forbidden_count   INTEGER NOT NULL DEFAULT 0,
  used_count        INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT,
  proxy_url         TEXT,
  proxy_identity    TEXT,
  lease_token       TEXT,
  lease_expires_at  BIGINT,
  created_at        BIGINT NOT NULL,
  updated_at        BIGINT NOT NULL
);

-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);
-- 候选查询要「按 (used_count, id) 排」。
CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);
-- 到期扫描要「按状态筛出带到期时间的行、再看 status_until 到没到」。
CREATE INDEX IF NOT EXISTS idx_accounts_status_until ON accounts(status, status_until);
-- ⚠️ **维护租约的候选查询**(D6)—— 认领时要按「租约空着或已过期」筛。
CREATE INDEX IF NOT EXISTS idx_accounts_lease ON accounts(status, lease_expires_at);
