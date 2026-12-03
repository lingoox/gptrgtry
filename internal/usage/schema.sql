CREATE TABLE IF NOT EXISTS usage_event (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  subject TEXT NOT NULL,
  images INTEGER NOT NULL,
  ok INTEGER NOT NULL,
  error_kind TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS usage_event_subject_at ON usage_event (subject, at);
