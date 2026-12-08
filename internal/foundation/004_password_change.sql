-- Akun yang dibuat atau direset admin wajib mengganti kata sandi saat login berikutnya.
ALTER TABLE accounts ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1));
PRAGMA user_version = 4;
