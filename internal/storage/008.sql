-- Journal revisions serialize launch intent, completion, recovery and sealing.
CREATE TABLE benchmark_schedules(
 project TEXT NOT NULL, study TEXT NOT NULL, revision INTEGER NOT NULL,
 document BLOB NOT NULL,
 PRIMARY KEY(project,study),
 FOREIGN KEY(project,study) REFERENCES benchmark_studies ON DELETE CASCADE
) STRICT;
CREATE TRIGGER benchmark_schedule_frozen BEFORE UPDATE ON benchmark_schedules
 WHEN (SELECT evidence FROM benchmark_studies WHERE project=OLD.project AND study=OLD.study) IS NOT NULL
 BEGIN SELECT RAISE(ABORT,'published schedule'); END;

CREATE TABLE benchmark_baselines(
 project TEXT NOT NULL, name TEXT NOT NULL, study TEXT NOT NULL,
 fingerprint TEXT NOT NULL, evidence_digest TEXT NOT NULL, previous TEXT,
 PRIMARY KEY(project,name),
 FOREIGN KEY(project,study) REFERENCES benchmark_studies ON DELETE CASCADE,
 FOREIGN KEY(project,previous) REFERENCES benchmark_baselines(project,name) ON DELETE CASCADE
) STRICT;
CREATE TRIGGER benchmark_baseline_frozen BEFORE UPDATE ON benchmark_baselines
 BEGIN SELECT RAISE(ABORT,'frozen baseline'); END;
