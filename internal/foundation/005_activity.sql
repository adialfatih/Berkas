-- Waktu unggah dan perubahan terakhir setiap item.
ALTER TABLE items ADD COLUMN created_at INTEGER;
ALTER TABLE items ADD COLUMN updated_at INTEGER;
CREATE TRIGGER items_stamp_insert AFTER INSERT ON items
BEGIN
    UPDATE items SET created_at = unixepoch(), updated_at = unixepoch() WHERE id = NEW.id;
END;
CREATE TRIGGER items_stamp_update AFTER UPDATE OF name, parent_id ON items
BEGIN
    UPDATE items SET updated_at = unixepoch() WHERE id = NEW.id;
END;

-- Setiap pratinjau, pembukaan Detail akses, dan unduhan file.
CREATE TABLE file_events (
    id INTEGER PRIMARY KEY,
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    kind TEXT NOT NULL CHECK (kind IN ('view', 'download')),
    at INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE INDEX file_events_item ON file_events(item_id, kind, at);

-- File pegawai yang dihapus admin, agar pemilik mengetahuinya.
CREATE TABLE admin_removals (
    id INTEGER PRIMARY KEY,
    owner_id INTEGER NOT NULL REFERENCES accounts(id),
    actor_id INTEGER NOT NULL REFERENCES accounts(id),
    name TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    at INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE INDEX admin_removals_owner ON admin_removals(owner_id, at);
PRAGMA user_version = 5;
