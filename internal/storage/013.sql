CREATE TABLE skills(
 project TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 id TEXT NOT NULL, version TEXT NOT NULL,
 document TEXT NOT NULL CHECK(json_valid(document)),
 PRIMARY KEY(project,id,version)
) STRICT;

CREATE TRIGGER skill_immutable BEFORE UPDATE ON skills
 BEGIN SELECT RAISE(ABORT,'immutable skill'); END;
