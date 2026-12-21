CREATE TABLE evaluations(
 project TEXT NOT NULL, run TEXT NOT NULL, step TEXT NOT NULL,
 verifier TEXT NOT NULL, verdict TEXT NOT NULL,
 PRIMARY KEY(project,run,step),
 FOREIGN KEY(project,run,step) REFERENCES steps(project,run,id) ON DELETE CASCADE
) STRICT;
