CREATE TABLE tasks(
 project TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 id TEXT NOT NULL, label TEXT NOT NULL, check_label TEXT NOT NULL,
 PRIMARY KEY(project,id)
) STRICT;

CREATE TABLE runs(
 seq INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, task TEXT NOT NULL,
 id TEXT NOT NULL, attempt INTEGER NOT NULL, started TEXT NOT NULL,
 UNIQUE(project,id), UNIQUE(project,task,id), UNIQUE(project,task,attempt),
 FOREIGN KEY(project,task) REFERENCES tasks(project,id) ON DELETE CASCADE
) STRICT;
CREATE INDEX history ON runs(project,seq);

CREATE TABLE steps(
 project TEXT NOT NULL, run TEXT NOT NULL, id TEXT NOT NULL,
 role TEXT NOT NULL CHECK(role IN ('execute','observe','verify')),
 status TEXT NOT NULL, started TEXT NOT NULL, ended TEXT, duration INTEGER CHECK(duration>=0),
 owner INTEGER NOT NULL, exit_code INTEGER, digest TEXT,
 PRIMARY KEY(project,run,id),
 FOREIGN KEY(project,run) REFERENCES runs(project,id) ON DELETE CASCADE
) STRICT;
CREATE UNIQUE INDEX one_active ON steps(project,run) WHERE status='running';

CREATE TABLE events(
 seq INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, task TEXT NOT NULL,
 run TEXT NOT NULL, step TEXT NOT NULL, id TEXT NOT NULL,
 kind TEXT NOT NULL, occurred TEXT NOT NULL, duration INTEGER CHECK(duration>=0),
 UNIQUE(project,id),
 FOREIGN KEY(project,task,run) REFERENCES runs(project,task,id) ON DELETE CASCADE,
 FOREIGN KEY(project,run,step) REFERENCES steps(project,run,id) ON DELETE CASCADE
) STRICT;
CREATE INDEX timeline ON events(project,run,seq);
