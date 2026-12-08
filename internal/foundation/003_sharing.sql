CREATE TABLE move_history (
    id INTEGER PRIMARY KEY,
    item_id INTEGER NOT NULL,
    actor_id INTEGER NOT NULL REFERENCES accounts(id),
    summary TEXT NOT NULL,
    changed_at INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE INDEX moves_by_item ON move_history(item_id, id);
PRAGMA user_version = 3;
