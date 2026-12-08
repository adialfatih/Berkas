package foundation

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestartWithExistingData(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ruang #1?")
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	for _, dir := range []string{"bin", "data", "storage/files", "storage/tmp"} {
		info, err := os.Stat(filepath.Join(root, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("folder %q: %v", dir, err)
		}
	}
	const key = "0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(filepath.Join(store.FilesDir, key), []byte("uji"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = store.DB.Exec(`
		INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES (1,'rina','Rina','hash-uji','employee',1),
		                            (2,'budi','Budi','hash-uji','employee',1);
		INSERT INTO sessions VALUES ('token-hash-uji',1,1893456000);
		INSERT INTO items(id,owner_id,kind,name) VALUES (1,1,'folder','Laporan');
		INSERT INTO items(id,parent_id,owner_id,kind,name,original_name,storage_id,size_bytes)
		  VALUES (2,1,1,'file','Baru.txt','Asli.txt','0123456789abcdef0123456789abcdef',3);
		INSERT INTO direct_permissions VALUES (1,2);
		INSERT INTO access_history(item_id,actor_id,recipient_id,action) VALUES (1,1,2,'grant');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DB.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.DB.Close()
	var version int
	if err := reopened.DB.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != SchemaVersion {
		t.Fatalf("versi migrasi = %d, err = %v", version, err)
	}
	var storedKey string
	err = reopened.DB.QueryRow(`SELECT f.storage_id FROM items f
		JOIN items p ON p.id=f.parent_id
		JOIN accounts a ON a.id=f.owner_id
		JOIN sessions s ON s.account_id=a.id
		JOIN direct_permissions g ON g.item_id=p.id
		JOIN access_history h ON h.item_id=p.id AND h.recipient_id=g.recipient_id
		WHERE f.name='Baru.txt' AND f.original_name='Asli.txt' AND p.name='Laporan'
		AND a.username='rina' AND g.recipient_id=2 AND h.action='grant'`).Scan(&storedKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(reopened.FilesDir, storedKey))
	if err != nil || string(got) != "uji" {
		t.Fatalf("isi file = %q, err = %v", got, err)
	}
	for _, invalid := range []string{
		"UPDATE items SET parent_id=2 WHERE id=1",
		"UPDATE items SET parent_id=1 WHERE id=1",
		"UPDATE items SET owner_id=99 WHERE id=1",
		"INSERT INTO direct_permissions VALUES (1,2)",
	} {
		if _, err := reopened.DB.Exec(invalid); err == nil {
			t.Errorf("operasi seharusnya ditolak: %s", invalid)
		}
	}
}
