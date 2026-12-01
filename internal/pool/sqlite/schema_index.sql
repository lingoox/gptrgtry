-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);
