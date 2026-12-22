-- Existing artifacts have no expiry grant and remain ineligible for replay.
ALTER TABLE benchmark_artifacts ADD COLUMN expires_at INTEGER;
CREATE TABLE benchmark_rechecks(
 project TEXT NOT NULL, study TEXT NOT NULL, attempt TEXT NOT NULL,
 id TEXT NOT NULL, evaluator BLOB NOT NULL, verdict TEXT NOT NULL,
 reason TEXT NOT NULL, checked_at INTEGER NOT NULL,
 PRIMARY KEY(project,study,id),
 FOREIGN KEY(project,study,attempt) REFERENCES benchmark_artifacts ON DELETE CASCADE
) STRICT;
CREATE TRIGGER benchmark_recheck_frozen BEFORE UPDATE ON benchmark_rechecks
 BEGIN SELECT RAISE(ABORT,'frozen recheck'); END;
