-- State derives from the last committed event. No separate pointer to repair.
CREATE TABLE selection_history(
 seq INTEGER PRIMARY KEY AUTOINCREMENT,
 project TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 review TEXT NOT NULL, kind TEXT NOT NULL
 CHECK(kind IN ('proposed','approved','denied','activated','rolled_back')),
 recorded TEXT NOT NULL, document BLOB NOT NULL,
 UNIQUE(project,review,kind)
) STRICT;
CREATE INDEX selection_latest ON selection_history(project,seq);
CREATE TRIGGER selection_frozen BEFORE UPDATE ON selection_history
 BEGIN SELECT RAISE(ABORT,'immutable selection'); END;
CREATE TRIGGER selection_keep BEFORE DELETE ON selection_history
 WHEN EXISTS(SELECT 1 FROM projects WHERE id=OLD.project)
 BEGIN SELECT RAISE(ABORT,'immutable selection'); END;

-- The trusted controller supplies these identities before each attempt.
CREATE TABLE attempt_bindings(
 project TEXT NOT NULL, run TEXT NOT NULL,
 component TEXT NOT NULL, workload TEXT NOT NULL,
 PRIMARY KEY(project,run),
 FOREIGN KEY(project,run) REFERENCES runs(project,id) ON DELETE CASCADE
) STRICT;
CREATE TRIGGER binding_frozen BEFORE UPDATE ON attempt_bindings
 BEGIN SELECT RAISE(ABORT,'immutable binding'); END;
CREATE TRIGGER binding_keep BEFORE DELETE ON attempt_bindings
 WHEN EXISTS(SELECT 1 FROM projects WHERE id=OLD.project)
 BEGIN SELECT RAISE(ABORT,'immutable binding'); END;
