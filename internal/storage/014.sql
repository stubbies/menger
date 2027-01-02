-- Revoking an approval never erases previously reserved attempts.
CREATE TABLE inference_grants(
 project TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 pin TEXT NOT NULL CHECK(length(pin)=64),
 PRIMARY KEY(project,pin)
) STRICT;

CREATE TABLE inference_attempts(
 project TEXT NOT NULL, run TEXT NOT NULL, step TEXT NOT NULL,
 pin TEXT NOT NULL CHECK(length(pin)=64),
 provider TEXT NOT NULL, model TEXT NOT NULL, digest TEXT NOT NULL,
 reserved_micros INTEGER CHECK(reserved_micros>=0),
 PRIMARY KEY(project,run),
 FOREIGN KEY(project,run,step) REFERENCES steps(project,run,id) ON DELETE CASCADE
) STRICT;
CREATE INDEX inference_budget ON inference_attempts(project,pin);
CREATE TRIGGER inference_frozen BEFORE UPDATE ON inference_attempts
 BEGIN SELECT RAISE(ABORT,'immutable inference reservation'); END;
CREATE TRIGGER inference_keep BEFORE DELETE ON inference_attempts
 WHEN EXISTS(SELECT 1 FROM projects WHERE id=OLD.project)
 BEGIN SELECT RAISE(ABORT,'immutable inference reservation'); END;
