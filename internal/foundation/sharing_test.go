package foundation

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestSharingUpgradeAndRestart(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", filepath.Join(data, "filesharing.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec(initialSchema + transferSchema); err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec(`
		INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES(1,'rina','Rina','uji','employee',1),(2,'budi','Budi','uji','employee',1);
		INSERT INTO items(id,owner_id,name,kind) VALUES(1,1,'Lama','folder');
		INSERT INTO items(id,owner_id,parent_id,name,original_name,kind,storage_id,size_bytes)
			VALUES(2,1,1,'memo.txt','memo.txt','file','0123456789abcdef0123456789abcdef',3);
		INSERT INTO direct_permissions(item_id,recipient_id) VALUES(1,2);
		INSERT INTO access_history(item_id,actor_id,recipient_id,action) VALUES(1,1,2,'grant');`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.Detail(context.Background(), 2, 2)
		if err != nil || len(d.Sources) != 1 || d.Sources[0].Direct || d.Sources[0].Folder != "Lama" {
			t.Fatalf("detail turunan startup %d: %+v, %v", i, d, err)
		}
		d, err = s.Detail(context.Background(), 1, 1)
		if err != nil || len(d.Events) != 1 {
			t.Fatalf("riwayat startup %d: %+v, %v", i, d, err)
		}
		if err := s.DB.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
