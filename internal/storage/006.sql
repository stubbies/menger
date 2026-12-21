CREATE TABLE charges(
 project TEXT NOT NULL, run TEXT NOT NULL, step TEXT NOT NULL, category TEXT NOT NULL,
 currency TEXT NOT NULL, micros INTEGER CHECK(micros>=0), snapshot TEXT NOT NULL,
 PRIMARY KEY(project,run,step,category),
 FOREIGN KEY(project,run,step) REFERENCES steps(project,run,id) ON DELETE CASCADE
) STRICT;
