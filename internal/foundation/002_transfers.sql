ALTER TABLE items ADD COLUMN upload_token TEXT;
CREATE UNIQUE INDEX items_upload_token ON items(owner_id, upload_token) WHERE upload_token IS NOT NULL;
CREATE INDEX items_directory ON items(owner_id, parent_id, name);
CREATE TABLE removed_blobs (storage_id TEXT NOT NULL PRIMARY KEY);
PRAGMA user_version = 2;
