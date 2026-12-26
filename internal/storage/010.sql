-- One non-refundable allocation per experiment, including interrupted work.
CREATE TABLE experiment_reservations(
 project TEXT NOT NULL, study TEXT NOT NULL,
 runs INTEGER NOT NULL CHECK(runs>0),
 wall_ms INTEGER NOT NULL CHECK(wall_ms>0),
 micros INTEGER NOT NULL CHECK(micros>=0),
 basis TEXT NOT NULL, approval BLOB NOT NULL,
 PRIMARY KEY(project,study),
 FOREIGN KEY(project) REFERENCES projects ON DELETE CASCADE
) STRICT;
CREATE TRIGGER experiment_reservation_frozen BEFORE UPDATE ON experiment_reservations
 BEGIN SELECT RAISE(ABORT,'frozen reservation'); END;

CREATE TRIGGER experiment_study_no_reuse BEFORE INSERT ON benchmark_studies
 WHEN EXISTS(SELECT 1 FROM experiment_reservations WHERE project=NEW.project AND study=NEW.study)
 BEGIN SELECT RAISE(ABORT,'reserved study'); END;
