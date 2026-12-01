-- 账号池的窄账号表(规格 §12.2)。
--
-- ⚠️ 画像不在表里:16 个指纹维度全在 browserfp 的模板库,这里只存 fingerprint_id。
-- ⚠️ device_id 必须 UNIQUE —— 两个号共用一个 device_id =「同一台机器登了两个号」,
--    比共用指纹严重得多。
--
-- 额外加两列租约字段(lease_token / lease_expires_at):
-- 分布式阶段要解决「两节点同时拿到同一账号」,靠的就是这一对。
--
-- 所有时间列都是**整数秒**(UNIX 时间戳),不用字符串也不用毫秒 ——
-- 毫秒会让「秒精度」的约定在某一层被悄悄违反。
CREATE TABLE IF NOT EXISTS accounts (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  email             TEXT    NOT NULL UNIQUE,
  access_token      TEXT,
  refresh_token     TEXT,
  status            TEXT    NOT NULL,
  status_until      INTEGER,
  fingerprint_id    INTEGER NOT NULL,
  device_id         TEXT    NOT NULL UNIQUE,
  -- session_id 是会话标识,进 oai-session-id 头;空 = 没单独设(回落 device_id)。
  -- ⚠️ UNIQUE 允许出现多个 NULL,所以「没设会话 id」的账号可以有任意多个。
  session_id        TEXT    UNIQUE,
  image_remaining   INTEGER,
  image_reset_at    INTEGER,
  quota_checked_at  INTEGER,
  forbidden_count   INTEGER NOT NULL DEFAULT 0,
  used_count        INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT,
  proxy_url         TEXT,
  proxy_identity    TEXT,
  lease_token       TEXT,
  lease_expires_at  INTEGER,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL
);
