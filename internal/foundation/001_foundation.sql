CREATE TABLE accounts (
    id INTEGER PRIMARY KEY,
    username TEXT NOT NULL UNIQUE COLLATE NOCASE,
    display_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('employee', 'admin')),
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1))
);

CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY NOT NULL,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);
CREATE INDEX sessions_account ON sessions(account_id);

CREATE TABLE items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id INTEGER REFERENCES items(id) ON DELETE RESTRICT,
    owner_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL CHECK (kind IN ('file', 'folder')),
    name TEXT NOT NULL CHECK (length(name) > 0),
    original_name TEXT,
    storage_id TEXT UNIQUE,
    size_bytes INTEGER,
    CHECK (
        (kind = 'folder' AND storage_id IS NULL AND original_name IS NULL AND size_bytes IS NULL)
        OR (kind = 'file' AND storage_id IS NOT NULL AND length(storage_id) = 32
            AND storage_id NOT GLOB '*[^0-9a-f]*' AND original_name IS NOT NULL
            AND length(original_name) > 0 AND size_bytes IS NOT NULL AND size_bytes >= 0)
    )
);
CREATE INDEX items_parent ON items(parent_id);
CREATE INDEX items_owner ON items(owner_id);

CREATE TRIGGER items_check_parent_insert BEFORE INSERT ON items
WHEN NEW.parent_id IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'parent must be an existing folder')
    WHERE NOT EXISTS (SELECT 1 FROM items WHERE id = NEW.parent_id AND kind = 'folder');
END;

CREATE TRIGGER items_check_parent_update BEFORE UPDATE OF parent_id ON items
WHEN NEW.parent_id IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'parent must be an existing folder')
    WHERE NOT EXISTS (SELECT 1 FROM items WHERE id = NEW.parent_id AND kind = 'folder');
    SELECT RAISE(ABORT, 'folder cycle') WHERE EXISTS (
        WITH RECURSIVE ancestors(id) AS (
            SELECT NEW.parent_id
            UNION ALL
            SELECT items.parent_id FROM items JOIN ancestors ON items.id = ancestors.id
            WHERE items.parent_id IS NOT NULL
        )
        SELECT 1 FROM ancestors WHERE id = NEW.id
    );
END;

CREATE TRIGGER items_keep_kind BEFORE UPDATE OF kind ON items WHEN NEW.kind <> OLD.kind
BEGIN
    SELECT RAISE(ABORT, 'item kind cannot change');
END;

-- A NULL recipient grants access to all active accounts.
CREATE TABLE direct_permissions (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    recipient_id INTEGER REFERENCES accounts(id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX direct_recipient ON direct_permissions(item_id, recipient_id) WHERE recipient_id IS NOT NULL;
CREATE UNIQUE INDEX direct_public ON direct_permissions(item_id) WHERE recipient_id IS NULL;
CREATE INDEX permissions_by_recipient ON direct_permissions(recipient_id);

-- Keep the item identity in the audit record after its deletion.
CREATE TABLE access_history (
    id INTEGER PRIMARY KEY,
    item_id INTEGER NOT NULL,
    actor_id INTEGER NOT NULL REFERENCES accounts(id),
    recipient_id INTEGER REFERENCES accounts(id),
    action TEXT NOT NULL CHECK (action IN ('grant', 'revoke')),
    changed_at INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE INDEX history_by_item ON access_history(item_id, id);

PRAGMA user_version = 1;
