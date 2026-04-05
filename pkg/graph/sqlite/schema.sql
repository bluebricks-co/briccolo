CREATE TABLE IF NOT EXISTS files (
    id              TEXT PRIMARY KEY,
    path            TEXT NOT NULL UNIQUE,
    hash            TEXT NOT NULL,
    parser          TEXT NOT NULL,
    last_indexed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS nodes (
    id              TEXT PRIMARY KEY,
    type            TEXT NOT NULL,
    label           TEXT NOT NULL,
    properties_json TEXT,
    file_path       TEXT,
    start_line      INTEGER,
    end_line        INTEGER
);

CREATE TABLE IF NOT EXISTS edges (
    id              TEXT PRIMARY KEY,
    source_id       TEXT NOT NULL,
    target_id       TEXT NOT NULL,
    type            TEXT NOT NULL,
    properties_json TEXT,
    is_cycle        BOOLEAN DEFAULT FALSE
);

CREATE TABLE IF NOT EXISTS pages (
    id          TEXT PRIMARY KEY,
    node_id     TEXT REFERENCES nodes(id),
    parent_id   TEXT REFERENCES pages(id),
    content     TEXT NOT NULL,
    depth       INTEGER NOT NULL,
    start_line  INTEGER,
    end_line    INTEGER
);

CREATE TABLE IF NOT EXISTS communities (
    id          TEXT PRIMARY KEY,
    label       TEXT,
    summary     TEXT,
    node_ids    TEXT,
    level       INTEGER,
    created_at  DATETIME
);

CREATE INDEX IF NOT EXISTS idx_nodes_type     ON nodes(type);
CREATE INDEX IF NOT EXISTS idx_nodes_filepath ON nodes(file_path);
CREATE INDEX IF NOT EXISTS idx_edges_source   ON edges(source_id);
CREATE INDEX IF NOT EXISTS idx_edges_target   ON edges(target_id);

CREATE VIRTUAL TABLE IF NOT EXISTS nodes_fts USING fts5(
    id UNINDEXED,
    label,
    properties_json,
    content='nodes',
    content_rowid='rowid'
);

CREATE TRIGGER IF NOT EXISTS nodes_ai AFTER INSERT ON nodes BEGIN
    INSERT INTO nodes_fts(rowid, id, label, properties_json)
    VALUES (new.rowid, new.id, new.label, new.properties_json);
END;

CREATE TRIGGER IF NOT EXISTS nodes_ad AFTER DELETE ON nodes BEGIN
    INSERT INTO nodes_fts(nodes_fts, rowid, id, label, properties_json)
    VALUES ('delete', old.rowid, old.id, old.label, old.properties_json);
END;
