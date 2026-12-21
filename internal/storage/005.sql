CREATE TABLE measurements(
 project TEXT NOT NULL, run TEXT NOT NULL, step TEXT NOT NULL,
 source TEXT NOT NULL, samples INTEGER NOT NULL, incomplete INTEGER NOT NULL,
 input INTEGER, cached INTEGER, output INTEGER, reasoning INTEGER,
 input_seen INTEGER NOT NULL,cached_seen INTEGER NOT NULL,output_seen INTEGER NOT NULL,reasoning_seen INTEGER NOT NULL,
 PRIMARY KEY(project,run,step,source),
 FOREIGN KEY(project,run,step) REFERENCES steps(project,run,id) ON DELETE CASCADE
) STRICT;
