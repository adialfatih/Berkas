package foundation

import (
	"context"
	"database/sql"
	"strings"
)

// RecordEvent notes that an account viewed or downloaded a file.
func (s *Store) RecordEvent(ctx context.Context, item, account int64, kind string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO file_events(item_id,account_id,kind) VALUES(?,?,?)", item, account, kind)
	return err
}

type PersonActivity struct {
	Name, Username   string
	Views, Downloads int
	Last             int64
}

type FileActivity struct {
	Views, Downloads       int
	LastView, LastDownload int64
	Created, Updated       int64
	People                 []PersonActivity
}

// Activity summarizes who opened or downloaded a file the owner holds.
func (s *Store) Activity(ctx context.Context, owner, item int64) (FileActivity, error) {
	var a FileActivity
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(i.created_at,0),coalesce(i.updated_at,0),
		count(e.id) FILTER (WHERE e.kind='view'), count(e.id) FILTER (WHERE e.kind='download'),
		coalesce(max(e.at) FILTER (WHERE e.kind='view'),0), coalesce(max(e.at) FILTER (WHERE e.kind='download'),0)
		FROM items i LEFT JOIN file_events e ON e.item_id=i.id WHERE i.id=? AND i.owner_id=? GROUP BY i.id`, item, owner).
		Scan(&a.Created, &a.Updated, &a.Views, &a.Downloads, &a.LastView, &a.LastDownload)
	if err != nil {
		return a, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.display_name,a.username,
		count(*) FILTER (WHERE e.kind='view'), count(*) FILTER (WHERE e.kind='download'), max(e.at)
		FROM file_events e JOIN accounts a ON a.id=e.account_id WHERE e.item_id=?
		GROUP BY a.id ORDER BY max(e.at) DESC`, item)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PersonActivity
		if err := rows.Scan(&p.Name, &p.Username, &p.Views, &p.Downloads, &p.Last); err != nil {
			return a, err
		}
		a.People = append(a.People, p)
	}
	return a, rows.Err()
}

type MonitoredFile struct {
	ID, OwnerID                      int64
	Name, Owner, OwnerUsername, Path string
	Size, Created, Updated           int64
	Views, Downloads                 int
	LastDownload, LastUsed           int64
}

type FileFilter struct {
	Term     string
	Owner    int64
	IdleDays int
	Sort     string
	Limit    int
}

// MonitorFiles lists every account's files for the admin, with activity.
// LastUsed is the latest of the last view, download, upload, or change.
func (s *Store) MonitorFiles(ctx context.Context, f FileFilter) ([]MonitoredFile, int, error) {
	where := []string{"i.kind='file'"}
	var args []any
	if f.Term != "" {
		where = append(where, "i.name LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(f.Term)+"%")
	}
	if f.Owner != 0 {
		where = append(where, "i.owner_id=?")
		args = append(args, f.Owner)
	}
	having := ""
	if f.IdleDays > 0 {
		having = " WHERE last_used <= unixepoch() - ?"
		args = append(args, f.IdleDays*86400)
	}
	order := "last_used ASC, size DESC"
	switch f.Sort {
	case "besar":
		order = "size DESC, last_used ASC"
	case "baru":
		order = "created DESC"
	case "unduh":
		order = "downloads DESC, last_used DESC"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 300
	}
	query := `WITH RECURSIVE up(item,id,parent_id,name,depth) AS (
		SELECT i.id,p.id,p.parent_id,p.name,0 FROM items i JOIN items p ON p.id=i.parent_id WHERE i.kind='file'
		UNION ALL SELECT up.item,p.id,p.parent_id,p.name,up.depth+1 FROM up JOIN items p ON p.id=up.parent_id
	), paths AS (SELECT item, group_concat(name,' / ') AS path FROM (SELECT item,name FROM up ORDER BY item,depth DESC) GROUP BY item),
	files AS (
		SELECT i.id,i.owner_id,i.name,a.display_name AS owner,a.username,coalesce(paths.path,'') AS path,
			i.size_bytes AS size,coalesce(i.created_at,0) AS created,coalesce(i.updated_at,0) AS updated,
			(SELECT count(*) FROM file_events e WHERE e.item_id=i.id AND e.kind='view') AS views,
			(SELECT count(*) FROM file_events e WHERE e.item_id=i.id AND e.kind='download') AS downloads,
			coalesce((SELECT max(at) FROM file_events e WHERE e.item_id=i.id AND e.kind='download'),0) AS last_download,
			max(coalesce(i.updated_at,0),coalesce((SELECT max(at) FROM file_events e WHERE e.item_id=i.id),0)) AS last_used
		FROM items i JOIN accounts a ON a.id=i.owner_id LEFT JOIN paths ON paths.item=i.id
		WHERE ` + strings.Join(where, " AND ") + `)
	SELECT id,owner_id,name,owner,username,path,size,created,updated,views,downloads,last_download,last_used,count(*) OVER ()
	FROM files` + having + ` ORDER BY ` + order + `, id LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var list []MonitoredFile
	total := 0
	for rows.Next() {
		var m MonitoredFile
		if err := rows.Scan(&m.ID, &m.OwnerID, &m.Name, &m.Owner, &m.OwnerUsername, &m.Path, &m.Size, &m.Created, &m.Updated,
			&m.Views, &m.Downloads, &m.LastDownload, &m.LastUsed, &total); err != nil {
			return nil, 0, err
		}
		list = append(list, m)
	}
	return list, total, rows.Err()
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

type AccountUse struct {
	ID                   int64
	Name, Username, Role string
	Active               bool
	Files                int
	Bytes                int64
}

// AccountUsage lists the storage each account fills, largest first.
func (s *Store) AccountUsage(ctx context.Context) ([]AccountUse, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.display_name,a.username,a.role,a.active,
		count(i.id),coalesce(sum(i.size_bytes),0)
		FROM accounts a LEFT JOIN items i ON i.owner_id=a.id AND i.kind='file'
		GROUP BY a.id ORDER BY coalesce(sum(i.size_bytes),0) DESC, a.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []AccountUse
	for rows.Next() {
		var u AccountUse
		if err := rows.Scan(&u.ID, &u.Name, &u.Username, &u.Role, &u.Active, &u.Files, &u.Bytes); err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}

type RemovedFile struct {
	ID, Owner   int64
	Name, Actor string
	Size, At    int64
}

// FilesByID returns the files among ids, for the admin's delete confirmation.
func (s *Store) FilesByID(ctx context.Context, ids []int64) ([]RemovedFile, error) {
	var list []RemovedFile
	for _, id := range ids {
		var f RemovedFile
		err := s.DB.QueryRowContext(ctx, `SELECT i.id,i.owner_id,i.name,a.display_name,i.size_bytes FROM items i
			JOIN accounts a ON a.id=i.owner_id WHERE i.id=? AND i.kind='file'`, id).Scan(&f.ID, &f.Owner, &f.Name, &f.Actor, &f.Size)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, nil
}

// AdminRemoveFiles deletes files of any owner, records each removal for the
// owner to see, and purges the stored content. Folders are never removed here.
func (s *Store) AdminRemoveFiles(ctx context.Context, actor int64, ids []int64) (int, int64, error) {
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.close()
	var keys []string
	var bytes int64
	for _, id := range ids {
		var owner, size int64
		var name, key string
		err := tx.QueryRowContext(ctx, "SELECT owner_id,name,storage_id,size_bytes FROM items WHERE id=? AND kind='file'", id).Scan(&owner, &name, &key, &size)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO removed_blobs VALUES(?)", key); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO admin_removals(owner_id,actor_id,name,size_bytes) VALUES(?,?,?,?)", owner, actor, name, size); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE id=?", id); err != nil {
			return 0, 0, err
		}
		keys = append(keys, key)
		bytes += size
	}
	if err := tx.commit(); err != nil {
		return 0, 0, err
	}
	for _, key := range keys {
		if err := s.purgeBlob(context.Background(), key); err != nil {
			return len(keys), bytes, err
		}
	}
	return len(keys), bytes, nil
}

// RemovedByAdmin lists the owner's files an admin deleted in the last 90 days.
func (s *Store) RemovedByAdmin(ctx context.Context, owner int64) ([]RemovedFile, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id,r.owner_id,r.name,a.display_name,r.size_bytes,r.at FROM admin_removals r
		JOIN accounts a ON a.id=r.actor_id WHERE r.owner_id=? AND r.at > unixepoch()-90*86400 ORDER BY r.at DESC LIMIT 50`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []RemovedFile
	for rows.Next() {
		var f RemovedFile
		if err := rows.Scan(&f.ID, &f.Owner, &f.Name, &f.Actor, &f.Size, &f.At); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}
