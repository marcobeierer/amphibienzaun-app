ALTER TABLE sessions RENAME TO sessions_old;

CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  role TEXT NOT NULL CHECK (role IN ('form', 'admin')),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);

INSERT INTO sessions (id, role, created_at, expires_at)
SELECT
  id,
  CASE
    WHEN role = 'user' THEN 'form'
    ELSE role
  END,
  created_at,
  expires_at
FROM sessions_old
WHERE role IN ('form', 'user', 'admin');

DROP TABLE sessions_old;
