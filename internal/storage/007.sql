CREATE TABLE benchmark_definitions(
 project TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 digest TEXT NOT NULL, document BLOB NOT NULL,
 PRIMARY KEY(project,digest)
) STRICT;

-- NULL evidence reserves a study until its single terminal publication.
CREATE TABLE benchmark_studies(
 project TEXT NOT NULL, study TEXT NOT NULL, definition TEXT NOT NULL, evidence BLOB,
 PRIMARY KEY(project,study),
 FOREIGN KEY(project,definition) REFERENCES benchmark_definitions(project,digest) ON DELETE CASCADE
) STRICT;
CREATE TRIGGER benchmark_frozen BEFORE UPDATE ON benchmark_studies
 WHEN OLD.evidence IS NOT NULL OR NEW.definition<>OLD.definition OR NEW.study<>OLD.study OR NEW.project<>OLD.project
 BEGIN SELECT RAISE(ABORT,'frozen study'); END;

CREATE TABLE benchmark_pins(
 project TEXT NOT NULL, study TEXT NOT NULL, role TEXT NOT NULL,
 id TEXT NOT NULL, version TEXT NOT NULL, digest TEXT NOT NULL,
 PRIMARY KEY(project,study,role,id),
 FOREIGN KEY(project,study) REFERENCES benchmark_studies ON DELETE CASCADE
) STRICT;
CREATE TABLE benchmark_slots(
 project TEXT NOT NULL, study TEXT NOT NULL, slot TEXT NOT NULL,
 arm TEXT NOT NULL, case_id TEXT NOT NULL, repetition INTEGER NOT NULL, warmup INTEGER NOT NULL,
 PRIMARY KEY(project,study,slot), UNIQUE(project,study,arm,case_id,repetition,warmup),
 FOREIGN KEY(project,study) REFERENCES benchmark_studies ON DELETE CASCADE
) STRICT;
CREATE TABLE benchmark_attempts(
 project TEXT NOT NULL, study TEXT NOT NULL, slot TEXT NOT NULL, attempt TEXT NOT NULL,
 ordinal INTEGER NOT NULL, status TEXT NOT NULL,
 PRIMARY KEY(project,study,attempt), UNIQUE(project,study,slot,ordinal),
 FOREIGN KEY(project,study,slot) REFERENCES benchmark_slots ON DELETE CASCADE
) STRICT;
CREATE TABLE benchmark_checks(
 project TEXT NOT NULL, study TEXT NOT NULL, attempt TEXT NOT NULL,
 evaluator TEXT NOT NULL, verdict TEXT NOT NULL,
 PRIMARY KEY(project,study,attempt,evaluator),
 FOREIGN KEY(project,study,attempt) REFERENCES benchmark_attempts ON DELETE CASCADE
) STRICT;
CREATE TABLE benchmark_measurements(
 project TEXT NOT NULL, study TEXT NOT NULL, attempt TEXT NOT NULL, document BLOB NOT NULL,
 PRIMARY KEY(project,study,attempt),
 FOREIGN KEY(project,study,attempt) REFERENCES benchmark_attempts ON DELETE CASCADE
) STRICT;
CREATE TRIGGER benchmark_frozen_measurements BEFORE UPDATE ON benchmark_measurements
 BEGIN SELECT RAISE(ABORT,'frozen measurements'); END;
CREATE TABLE benchmark_artifacts(
 project TEXT NOT NULL, study TEXT NOT NULL, attempt TEXT NOT NULL, content BLOB NOT NULL,
 PRIMARY KEY(project,study,attempt),
 FOREIGN KEY(project,study,attempt) REFERENCES benchmark_attempts ON DELETE CASCADE
) STRICT;
