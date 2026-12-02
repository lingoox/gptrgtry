-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);

-- 候选查询要「按 (used_count, id) 排」—— 光有 idx_accounts_status 仍要先把所有 fresh 行
-- 排一遍(temp b-tree)再截 LIMIT,DB 侧还是 O(账号数)。
CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);

-- 到期扫描要「按状态筛出带到期时间的行、再看 status_until 到没到」——
-- 没有这个索引,SQLite 要把符合 status 的全部行取出来再过滤 status_until,DB 侧是 O(账号数)。
CREATE INDEX IF NOT EXISTS idx_accounts_status_until ON accounts(status, status_until);
