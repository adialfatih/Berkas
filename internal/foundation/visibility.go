package foundation

import (
	"context"
	"database/sql"
)

// Ownership applies to a single item. Only explicit grants propagate downwards.
const visibleCTE = `WITH RECURSIVE granted(id) AS (
	SELECT item_id FROM direct_permissions WHERE recipient_id=?1 OR recipient_id IS NULL
	UNION SELECT i.id FROM items i JOIN granted g ON g.id=i.parent_id
), visible(id) AS (
	SELECT id FROM granted UNION SELECT id FROM items WHERE owner_id=?1
) `

const ancestorCTE = `WITH RECURSIVE ancestors(id,parent_id) AS (
	SELECT id,parent_id FROM items WHERE id=?1
	UNION ALL SELECT i.id,i.parent_id FROM items i JOIN ancestors a ON a.parent_id=i.id
) `

type ListedItem struct {
	ID, OwnerID       int64
	Name, Kind, Owner string
}

type Source struct {
	SourceID, Recipient   int64
	RecipientName, Folder string
	Direct                bool
}

type Event struct{ When, Actor, Description string }

type Access struct {
	ListedItem
	Sources  []Source
	Children []ListedItem
	Events   []Event
}

func (s *Store) DownloadInfo(ctx context.Context, user, id int64) (string, string, error) {
	var key, name string
	err := s.DB.QueryRowContext(ctx, ancestorCTE+`SELECT storage_id,name FROM items WHERE id=?1 AND kind='file' AND
		(owner_id=?2 OR EXISTS(SELECT 1 FROM ancestors JOIN direct_permissions p ON p.item_id=ancestors.id
		WHERE p.recipient_id=?2 OR p.recipient_id IS NULL))`, id, user).Scan(&key, &name)
	return key, name, err
}

type rowsQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const listColumns = `SELECT i.id,i.name,i.kind,i.owner_id,a.display_name FROM items i JOIN accounts a ON a.id=i.owner_id `
const listOrder = ` ORDER BY i.kind='folder' DESC,i.name COLLATE NOCASE,i.id`

func listed(ctx context.Context, q rowsQuerier, query string, args ...any) ([]ListedItem, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []ListedItem
	for rows.Next() {
		var i ListedItem
		if err := rows.Scan(&i.ID, &i.Name, &i.Kind, &i.OwnerID, &i.Owner); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

// Library searches across all depths. Each collection starts only at grants
// of its own type, even when several scopes overlap on the same item.
func (s *Store) Library(ctx context.Context, user int64, scope, term string) ([]ListedItem, error) {
	const filter = ` AND instr(lower(i.name),lower(?2))>0`
	switch scope {
	case "semua":
		return listed(ctx, s.DB, visibleCTE+listColumns+`JOIN visible v ON v.id=i.id WHERE 1=1`+filter+listOrder, user, term)
	case "saya":
		return listed(ctx, s.DB, listColumns+`WHERE i.owner_id=?1`+filter+listOrder, user, term)
	case "publik", "dibagikan":
		match := "recipient_id IS NULL"
		ownerFilter := ""
		if scope == "dibagikan" {
			match = "recipient_id=?1"
			ownerFilter = " AND i.owner_id<>?1"
		}
		query := `WITH RECURSIVE collection(id) AS (
			SELECT item_id FROM direct_permissions WHERE ` + match + `
			UNION SELECT i.id FROM items i JOIN collection c ON i.parent_id=c.id
		) ` + listColumns + `JOIN collection c ON c.id=i.id WHERE 1=1` + ownerFilter + filter + listOrder
		return listed(ctx, s.DB, query, user, term)
	default:
		return nil, sql.ErrNoRows
	}
}

func (s *Store) Detail(ctx context.Context, user, id int64) (Access, error) {
	var d Access
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, visibleCTE+listColumns+`JOIN visible v ON v.id=i.id WHERE i.id=?2`, user, id).Scan(&d.ID, &d.Name, &d.Kind, &d.OwnerID, &d.Owner)
	if err != nil {
		return d, err
	}
	rows, err := tx.QueryContext(ctx, visibleCTE+`, ancestors(id,parent_id) AS (
		SELECT id,parent_id FROM items WHERE id=?2
		UNION ALL SELECT i.id,i.parent_id FROM items i JOIN ancestors a ON a.parent_id=i.id
	) SELECT p.item_id,coalesce(p.recipient_id,0),coalesce(u.display_name||' ('||u.username||')','Semua pegawai'),
		CASE WHEN v.id IS NULL THEN '' ELSE i.name END
		FROM ancestors a JOIN items i ON i.id=a.id JOIN direct_permissions p ON p.item_id=i.id
		LEFT JOIN visible v ON v.id=i.id LEFT JOIN accounts u ON u.id=p.recipient_id
		WHERE p.recipient_id IS NULL OR u.active=1 ORDER BY i.id=?2 DESC,i.id,p.recipient_id`, user, id)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var g Source
		if err := rows.Scan(&g.SourceID, &g.Recipient, &g.RecipientName, &g.Folder); err != nil {
			rows.Close()
			return d, err
		}
		g.Direct = g.SourceID == id
		d.Sources = append(d.Sources, g)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return d, err
	}
	if d.Kind == "folder" {
		d.Children, err = listed(ctx, tx, visibleCTE+listColumns+`JOIN visible v ON v.id=i.id WHERE i.parent_id=?2`+listOrder, user, id)
		if err != nil {
			return d, err
		}
	}
	if d.OwnerID == user {
		rows, err := tx.QueryContext(ctx, `SELECT datetime(changed_at,'unixepoch'),actor,description FROM (
			SELECT h.changed_at,h.id,a.display_name AS actor,CASE h.action WHEN 'grant' THEN 'Memberikan akses kepada ' ELSE 'Mencabut akses dari ' END ||
				coalesce(u.display_name||' ('||u.username||')','Semua pegawai') AS description
			FROM access_history h JOIN accounts a ON a.id=h.actor_id LEFT JOIN accounts u ON u.id=h.recipient_id WHERE h.item_id=?1
			UNION ALL SELECT m.changed_at,m.id,a.display_name,m.summary FROM move_history m JOIN accounts a ON a.id=m.actor_id WHERE m.item_id=?1
		) ORDER BY changed_at DESC,id DESC`, id)
		if err != nil {
			return d, err
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			if err := rows.Scan(&e.When, &e.Actor, &e.Description); err != nil {
				return d, err
			}
			d.Events = append(d.Events, e)
		}
		if err := rows.Err(); err != nil {
			return d, err
		}
	}
	return d, nil
}
