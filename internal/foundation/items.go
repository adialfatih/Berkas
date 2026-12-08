package foundation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrName     = errors.New("Nama file atau folder tidak valid.")
	ErrConflict = errors.New("Nama tersebut sudah dipakai di folder tujuan.")
	ErrCycle    = errors.New("Folder tujuan berada di dalam folder yang dipindahkan.")
	ErrMixed    = errors.New("Folder berisi item milik pegawai lain. Penghapusan ditolak.")
	ErrChanged  = errors.New("Isi atau lokasi item berubah. Periksa kembali sebelum menghapus.")
)

type Item struct {
	ID, Parent int64
	Name, Kind string
	Size       int64
}

// SQLite can leave a transaction open after COMMIT returns SQLITE_BUSY.
// Discard that connection before checking durable state or accepting a retry.
type fileWrite struct {
	*sql.Tx
	conn *sql.Conn
}

func (s *Store) beginFileWrite(ctx context.Context) (*fileWrite, error) {
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &fileWrite{tx, conn}, nil
}

func (w *fileWrite) close() {
	w.Rollback()
	w.conn.Close()
}

func (w *fileWrite) commit() error {
	err := w.Tx.Commit()
	if err != nil {
		w.conn.Raw(func(any) error { return driver.ErrBadConn })
	}
	w.conn.Close()
	return err
}

type querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func owned(ctx context.Context, q querier, owner, id int64) (Item, error) {
	var item Item
	err := q.QueryRowContext(ctx, "SELECT id,coalesce(parent_id,0),name,kind FROM items WHERE id=? AND owner_id=?", id, owner).Scan(&item.ID, &item.Parent, &item.Name, &item.Kind)
	return item, err
}

func (s *Store) Owned(ctx context.Context, owner, id int64) (Item, error) {
	return owned(ctx, s.DB, owner, id)
}

func folder(ctx context.Context, q querier, owner, id int64) error {
	if id == 0 {
		return nil
	}
	var found int
	return q.QueryRowContext(ctx, "SELECT 1 FROM items WHERE id=? AND owner_id=? AND kind='folder'", id, owner).Scan(&found)
}

func (s *Store) CheckFolder(ctx context.Context, owner, id int64) error {
	return folder(ctx, s.DB, owner, id)
}

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && name != "." && name != ".." && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func splitPath(path string) ([]string, error) {
	parts := strings.Split(path, "/")
	for _, name := range parts {
		if !validName(name) {
			return nil, ErrName
		}
	}
	return parts, nil
}

func available(ctx context.Context, tx *sql.Tx, owner, parent, except int64, name string) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM items WHERE owner_id=? AND parent_id IS nullif(?,0) AND name=? AND id<>?)`, owner, parent, name, except).Scan(&exists)
	if err == nil && exists {
		return ErrConflict
	}
	return err
}

// Resolve each component under the caller's own directory tree in one write transaction.
func makeFolders(ctx context.Context, tx *sql.Tx, owner, parent int64, names []string, reuse bool) (int64, error) {
	if err := folder(ctx, tx, owner, parent); err != nil {
		return 0, err
	}
	for _, name := range names {
		var id int64
		var kind string
		err := tx.QueryRowContext(ctx, `SELECT id,kind FROM items WHERE owner_id=? AND parent_id IS nullif(?,0) AND name=? ORDER BY id LIMIT 1`, owner, parent, name).Scan(&id, &kind)
		switch {
		case err == nil:
			if !reuse || kind != "folder" {
				return 0, ErrConflict
			}
		case errors.Is(err, sql.ErrNoRows):
			result, err := tx.ExecContext(ctx, `INSERT INTO items(owner_id,parent_id,name,kind) VALUES(?,nullif(?,0),?,'folder')`, owner, parent, name)
			if err != nil {
				return 0, err
			}
			id, err = result.LastInsertId()
			if err != nil {
				return 0, err
			}
		default:
			return 0, err
		}
		parent = id
	}
	return parent, nil
}

func (s *Store) MakeFolder(ctx context.Context, owner, parent int64, path string, fromUpload bool) error {
	parts, err := splitPath(path)
	if err != nil || (!fromUpload && len(parts) != 1) {
		return ErrName
	}
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.close()
	if _, err := makeFolders(ctx, tx.Tx, owner, parent, parts, fromUpload); err != nil {
		return err
	}
	return tx.commit()
}

func (s *Store) Children(ctx context.Context, owner, parent int64) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,kind,coalesce(size_bytes,0) FROM items WHERE owner_id=? AND parent_id IS nullif(?,0)
		ORDER BY kind='folder' DESC,name COLLATE NOCASE,id`, owner, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Item
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.Name, &i.Kind, &i.Size); err != nil {
			return nil, err
		}
		result = append(result, i)
	}
	return result, rows.Err()
}

// Path returns the owner's folders from the top level down to id, inclusive.
func (s *Store) Path(ctx context.Context, owner, id int64) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `WITH RECURSIVE up(id,parent_id,name,kind,depth) AS (
		SELECT id,parent_id,name,kind,0 FROM items WHERE id=? AND owner_id=?
		UNION ALL SELECT i.id,i.parent_id,i.name,i.kind,up.depth+1 FROM items i JOIN up ON i.id=up.parent_id
		WHERE i.owner_id=?
	) SELECT id,coalesce(parent_id,0),name,kind FROM up ORDER BY depth DESC`, id, owner, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Item
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.Parent, &i.Name, &i.Kind); err != nil {
			return nil, err
		}
		result = append(result, i)
	}
	return result, rows.Err()
}

func (s *Store) Destinations(ctx context.Context, owner, exclude int64) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `WITH RECURSIVE dirs(id,path) AS (
		SELECT id,name FROM items WHERE parent_id IS NULL AND owner_id=? AND kind='folder' AND id<>?
		UNION ALL SELECT i.id,d.path||' / '||i.name FROM items i JOIN dirs d ON d.id=i.parent_id
		WHERE i.owner_id=? AND i.kind='folder' AND i.id<>?
	) SELECT id,path FROM dirs ORDER BY path COLLATE NOCASE,id`, owner, exclude, owner, exclude)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Item
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.Name); err != nil {
			return nil, err
		}
		result = append(result, i)
	}
	return result, rows.Err()
}

func (s *Store) Rename(ctx context.Context, owner, id int64, name string) (int64, error) {
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.close()
	item, err := owned(ctx, tx, owner, id)
	if err != nil {
		return 0, err
	}
	if !validName(name) {
		return 0, ErrName
	}
	if err := available(ctx, tx.Tx, owner, item.Parent, id, name); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE items SET name=? WHERE id=? AND owner_id=?", name, id, owner); err != nil {
		return 0, err
	}
	return item.Parent, tx.commit()
}

type Removal struct {
	Item  Item
	Count int
	Mixed bool
	Stamp string
}

type member struct {
	id  int64
	key string
}

// Read descendants deepest first to respect the parent foreign key during deletion.
func inspectRemoval(ctx context.Context, tx *sql.Tx, owner, id int64) (Removal, []member, error) {
	item, err := owned(ctx, tx, owner, id)
	preview := Removal{Item: item}
	if err != nil {
		return preview, nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE tree(id,depth) AS (
		SELECT ?,0 UNION ALL SELECT i.id,t.depth+1 FROM items i JOIN tree t ON t.id=i.parent_id
	) SELECT i.id,coalesce(i.parent_id,0),i.owner_id,i.name,coalesce(i.storage_id,'') FROM tree t
	JOIN items i ON i.id=t.id ORDER BY t.depth DESC,i.id`, id)
	if err != nil {
		return preview, nil, err
	}
	defer rows.Close()
	h := sha256.New()
	var members []member
	for rows.Next() {
		var m member
		var parent, who int64
		var name string
		if err := rows.Scan(&m.id, &parent, &who, &name, &m.key); err != nil {
			return preview, nil, err
		}
		preview.Mixed = preview.Mixed || who != owner
		fmt.Fprintf(h, "%d/%d/%d/%q\n", m.id, parent, who, name)
		members = append(members, m)
	}
	preview.Count = len(members)
	preview.Stamp = hex.EncodeToString(h.Sum(nil))
	return preview, members, rows.Err()
}

func (s *Store) PreviewRemoval(ctx context.Context, owner, id int64) (Removal, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Removal{}, err
	}
	defer tx.Rollback()
	p, _, err := inspectRemoval(ctx, tx, owner, id)
	return p, err
}

func (s *Store) Remove(ctx context.Context, owner, id int64, stamp string) (int64, error) {
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.close()
	p, members, err := inspectRemoval(ctx, tx.Tx, owner, id)
	if err != nil {
		return 0, err
	}
	if p.Mixed {
		return 0, ErrMixed
	}
	if p.Stamp != stamp {
		return 0, ErrChanged
	}
	for _, m := range members {
		if m.key != "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO removed_blobs VALUES(?)", m.key); err != nil {
				return 0, err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE id=? AND owner_id=?", m.id, owner); err != nil {
			return 0, err
		}
	}
	if err := tx.commit(); err != nil {
		return 0, err
	}
	for _, m := range members {
		if m.key != "" {
			if err := s.purgeBlob(context.Background(), m.key); err != nil {
				return p.Item.Parent, err
			}
		}
	}
	return p.Item.Parent, nil
}
