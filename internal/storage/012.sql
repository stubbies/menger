-- An explicit project grant selects one exact installation per component.
CREATE TABLE plugin_grants(
 project TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 component TEXT NOT NULL, pin TEXT NOT NULL CHECK(length(pin)=64),
 actions TEXT NOT NULL,
 PRIMARY KEY(project,component), UNIQUE(project,pin)
) STRICT;
