-- A schema can show one common diagram for all DBMS or a separate diagram for
-- each DBMS. The existing db_schemas diagram columns keep the common diagram;
-- per-DBMS diagrams live in db_schema_diagrams and are served with ?dbms=…
ALTER TABLE db_schemas
    ADD COLUMN diagram_mode TEXT NOT NULL DEFAULT 'single'
    CHECK (diagram_mode IN ('single', 'per-dbms'));

CREATE TABLE db_schema_diagrams (
    schema_id       BIGINT NOT NULL REFERENCES db_schemas (id) ON DELETE CASCADE,
    dbms            TEXT NOT NULL CHECK (dbms IN ('postgres', 'oracle')),
    diagram_type    TEXT NOT NULL DEFAULT 'none' CHECK (diagram_type IN ('none', 'image', 'mermaid')),
    diagram_mermaid TEXT NOT NULL DEFAULT '',
    diagram_image   BYTEA,
    diagram_mime    TEXT NOT NULL DEFAULT '',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (schema_id, dbms)
);
