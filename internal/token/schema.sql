-- 对外访问令牌的表。
--
-- ⚠️ **只存哈希,永远不存明文** —— 明文只在创建那一刻返回一次。
-- ⚠️ **id 是主键** —— 它是白名单里的「精确身份」,也是用量统计的归集键。
-- ⚠️ **secret_hash 唯一** —— 两个令牌撞同一个 secret 是不可能的,
-- 但这条 UNIQUE 让「哈希查表」能走索引,也能挡住实现写错时重复落库。
--
-- 所有时间列都是**整数秒**(UNIX 时间戳),与 internal/pool/sqlite 的口径一致。
CREATE TABLE IF NOT EXISTS access_token (
  id          TEXT    PRIMARY KEY,
  name        TEXT    NOT NULL,
  secret_hash TEXT    NOT NULL UNIQUE,
  created_at  INTEGER NOT NULL,
  revoked_at  INTEGER
);
