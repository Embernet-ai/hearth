-- Scripts and add-ons for Sheets and Documents. A script project belongs to one document and holds plain JavaScript files. What a script may do is what
-- the person who runs it granted it (script_grants), every run is kept (script_runs), and triggers and add-ons live beside the project.

-- +goose Up
CREATE TABLE script_projects (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    document_id uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    version     integer NOT NULL DEFAULT 1,
    created_by  uuid NOT NULL,
    updated_by  uuid NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (document_id)
);

CREATE TABLE script_files (
    project_id uuid NOT NULL REFERENCES script_projects(id) ON DELETE CASCADE,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    code       text NOT NULL CHECK (char_length(code) <= 1048576),
    position   integer NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, name)
);

-- A grant is one person giving one project one scope.
CREATE TABLE script_grants (
    project_id   uuid NOT NULL REFERENCES script_projects(id) ON DELETE CASCADE,
    principal_id uuid NOT NULL,
    scope        text NOT NULL CHECK (scope IN ('doc.read','doc.write','records.read','records.write','fetch','ui')),
    hosts        text[] NOT NULL DEFAULT '{}',
    granted_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, principal_id, scope)
);

CREATE TABLE script_runs (
    id           bigserial PRIMARY KEY,
    org_id       uuid NOT NULL,
    project_id   uuid REFERENCES script_projects(id) ON DELETE CASCADE,
    addon_id     uuid,
    document_id  uuid,
    principal_id uuid,
    function     text NOT NULL,
    source       text NOT NULL CHECK (source IN ('editor','menu','open','edit','change','time','custom','dialog','addon')),
    ok           boolean NOT NULL,
    error_kind   text NOT NULL DEFAULT '',
    error_text   text NOT NULL DEFAULT '',
    duration_ms  integer NOT NULL DEFAULT 0,
    calls        integer NOT NULL DEFAULT 0,
    logs         jsonb NOT NULL DEFAULT '[]',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX script_runs_project_idx ON script_runs (project_id, id DESC);
CREATE INDEX script_runs_org_idx ON script_runs (org_id, id DESC);

-- An installable trigger. A time one carries its schedule and the next moment it is due; it runs as the person who made it.
CREATE TABLE script_triggers (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    project_id    uuid NOT NULL REFERENCES script_projects(id) ON DELETE CASCADE,
    principal_id  uuid NOT NULL,
    event         text NOT NULL CHECK (event IN ('open','edit','change','time')),
    function      text NOT NULL CHECK (char_length(function) BETWEEN 1 AND 80),
    every         text NOT NULL DEFAULT '' CHECK (every IN ('','minutes','hour','day','week','month')),
    interval_n    integer NOT NULL DEFAULT 0,
    at_hour       integer NOT NULL DEFAULT 0 CHECK (at_hour BETWEEN 0 AND 23),
    weekday       integer NOT NULL DEFAULT 1 CHECK (weekday BETWEEN 0 AND 6),
    monthday      integer NOT NULL DEFAULT 1 CHECK (monthday BETWEEN 1 AND 28),
    zone          text NOT NULL DEFAULT 'America/New_York',
    next_run      timestamptz,
    failures      integer NOT NULL DEFAULT 0,
    enabled       boolean NOT NULL DEFAULT true,
    note          text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((event = 'time') = (every <> ''))
);
CREATE INDEX script_triggers_due_idx ON script_triggers (next_run) WHERE event = 'time' AND enabled;
CREATE INDEX script_triggers_project_idx ON script_triggers (project_id);

-- The script's own small store (Storage.get and set), one value of at most a few kilobytes per key.
CREATE TABLE script_store (
    owner_id uuid NOT NULL,
    key      text NOT NULL CHECK (char_length(key) BETWEEN 1 AND 100),
    value    jsonb NOT NULL,
    PRIMARY KEY (owner_id, key)
);

-- The page a script shows in a sandboxed panel (UI.html). The panel loads it by address, so the page is kept here for a few minutes.
CREATE TABLE script_frames (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    principal_id uuid NOT NULL,
    html         text NOT NULL CHECK (char_length(html) <= 262144),
    expires_at   timestamptz NOT NULL DEFAULT now() + interval '30 minutes'
);

-- An add-on is a script project published to the organization. Admins publish and withdraw; people install.
CREATE TABLE addons (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    description  text NOT NULL DEFAULT '',
    version      integer NOT NULL DEFAULT 1,
    runs_in      text[] NOT NULL DEFAULT '{sheet,document}',
    scopes       text[] NOT NULL DEFAULT '{}',
    files        jsonb NOT NULL,
    published_by uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    withdrawn_at timestamptz,
    UNIQUE (org_id, name)
);

CREATE TABLE addon_installs (
    addon_id     uuid NOT NULL REFERENCES addons(id) ON DELETE CASCADE,
    principal_id uuid NOT NULL,
    version      integer NOT NULL,
    scopes       text[] NOT NULL DEFAULT '{}',
    hosts        text[] NOT NULL DEFAULT '{}',
    installed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (addon_id, principal_id)
);

-- +goose Down
DROP TABLE addon_installs;
DROP TABLE script_frames;
DROP TABLE addons;
DROP TABLE script_store;
DROP TABLE script_triggers;
DROP TABLE script_runs;
DROP TABLE script_grants;
DROP TABLE script_files;
DROP TABLE script_projects;
