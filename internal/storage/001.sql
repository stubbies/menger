CREATE TABLE schema_migrations (
    revision INTEGER PRIMARY KEY CHECK (revision > 0),
    checksum TEXT NOT NULL,
    applied_at TEXT NOT NULL
) STRICT;
