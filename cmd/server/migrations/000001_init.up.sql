PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS species (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE,
  active INTEGER NOT NULL DEFAULT 1,
  collect_pairs INTEGER NOT NULL DEFAULT 1,
  collect_males INTEGER NOT NULL DEFAULT 1,
  collect_females INTEGER NOT NULL DEFAULT 1,
  collect_unknown INTEGER NOT NULL DEFAULT 1,
  sort_order INTEGER NOT NULL DEFAULT 0,
  deleted_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS reports (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  report_date TEXT NOT NULL,
  report_time TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('Morgens', 'Abends')),
  reporter_name TEXT NOT NULL,
  other_species_text TEXT,
  notes TEXT,
  deleted_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS report_species_counts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  report_id INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  pairs_count INTEGER NOT NULL DEFAULT 0 CHECK (pairs_count >= 0),
  males_count INTEGER NOT NULL DEFAULT 0 CHECK (males_count >= 0),
  females_count INTEGER NOT NULL DEFAULT 0 CHECK (females_count >= 0),
  unknown_count INTEGER NOT NULL DEFAULT 0 CHECK (unknown_count >= 0),
  UNIQUE (report_id, species_id),
  FOREIGN KEY(report_id) REFERENCES reports(id) ON DELETE CASCADE,
  FOREIGN KEY(species_id) REFERENCES species(id)
);

CREATE TABLE IF NOT EXISTS sessions (
  id TEXT PRIMARY KEY,
  role TEXT NOT NULL CHECK (role IN ('user', 'admin')),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_reports_deleted_at ON reports (deleted_at);
CREATE INDEX IF NOT EXISTS idx_species_deleted_at ON species (deleted_at);
