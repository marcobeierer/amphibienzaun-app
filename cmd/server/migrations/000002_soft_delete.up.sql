ALTER TABLE reports ADD COLUMN deleted_at TEXT;
ALTER TABLE species ADD COLUMN deleted_at TEXT;

CREATE INDEX IF NOT EXISTS idx_reports_deleted_at ON reports (deleted_at);
CREATE INDEX IF NOT EXISTS idx_species_deleted_at ON species (deleted_at);
