-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);

-- 候选查询要「按 (used_count, id) 排」—— 光有 idx_accounts_status 仍要先把所有 fresh 行
-- 排一遍(temp b-tree)再截 LIMIT,DB 侧还是 O(账号数)。
CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);
