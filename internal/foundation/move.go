package foundation

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
)

type ReachChange struct {
	Name        string
	Added, Lost int
}
type MoveReview struct {
	Item               Item
	Target             int64
	Destination, Stamp string
	Changes            []ReachChange
}

func inspectMove(ctx context.Context, tx *sql.Tx, item Item, target int64) (MoveReview, error) {
	p := MoveReview{Item: item, Target: target, Destination: "File Saya"}
	if target != 0 {
		var kind string
		err := tx.QueryRowContext(ctx, `SELECT name,kind FROM items WHERE id=? AND owner_id=(SELECT owner_id FROM items WHERE id=?)`, target, item.ID).Scan(&p.Destination, &kind)
		if err != nil {
			return p, err
		}
		if kind != "folder" {
			return p, sql.ErrNoRows
		}
	}
	var cycle bool
	if err := tx.QueryRowContext(ctx, ancestorCTE+"SELECT EXISTS(SELECT 1 FROM ancestors WHERE id=?2)", target, item.ID).Scan(&cycle); err != nil {
		return p, err
	}
	if cycle {
		return p, ErrCycle
	}
	// Internal grants move with the subtree. Only differences between the two
	// parent chains can change readership, so private moves need no subtree scan.
	var different bool
	err := tx.QueryRowContext(ctx, `WITH RECURSIVE chain(id,side) AS (
   VALUES(?1,0),(?2,1)
   UNION ALL SELECT i.parent_id,c.side FROM chain c JOIN items i ON i.id=c.id WHERE i.parent_id IS NOT NULL
 ) SELECT EXISTS(SELECT 1 FROM chain JOIN direct_permissions p ON p.item_id=chain.id
   GROUP BY p.recipient_id HAVING min(side)=max(side))`, item.Parent, target).Scan(&different)
	if err != nil || !different {
		return p, err
	}
	before, err := subtreeReach(ctx, tx, item.ID, item.Parent)
	if err != nil {
		return p, err
	}
	after, err := subtreeReach(ctx, tx, item.ID, target)
	if err != nil {
		return p, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT 0,'Semua pegawai (cakupan publik)' UNION ALL
		SELECT id,display_name||' ('||username||')' FROM accounts WHERE active=1 ORDER BY 1`)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var who int64
		var change ReachChange
		if err := rows.Scan(&who, &change.Name); err != nil {
			return p, err
		}
		for i, b := range before {
			has, will := b.allows(who), after[i].allows(who)
			if has && !will {
				change.Lost++
			}
			if !has && will {
				change.Added++
			}
		}
		if change.Added+change.Lost > 0 {
			p.Changes = append(p.Changes, change)
		}
	}
	if err := rows.Err(); err != nil {
		return p, err
	}
	p.Stamp = fingerprint(item, target, p.Destination, before, after, p.Changes)
	return p, nil
}

// Moves that leave readership unchanged keep the original single-submit workflow.
func (s *Store) Move(ctx context.Context, owner, id, target int64, confirmation *string) (MoveReview, error) {
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return MoveReview{}, err
	}
	defer tx.close()
	item, err := owned(ctx, tx, owner, id)
	if err != nil {
		return MoveReview{}, err
	}
	p, err := inspectMove(ctx, tx.Tx, item, target)
	if err != nil {
		return p, err
	}
	if err := available(ctx, tx.Tx, owner, target, id, item.Name); err != nil {
		return p, err
	}
	if confirmation != nil && *confirmation != p.Stamp {
		return p, ErrAccessChanged
	}
	if len(p.Changes) > 0 && confirmation == nil {
		return p, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE items SET parent_id=nullif(?,0) WHERE id=? AND owner_id=?", target, id, owner); err != nil {
		return p, err
	}
	if len(p.Changes) > 0 {
		var summary strings.Builder
		fmt.Fprintf(&summary, "Pindah ke %s.", p.Destination)
		for _, c := range p.Changes {
			fmt.Fprintf(&summary, " %s (+%d, −%d item).", c.Name, c.Added, c.Lost)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO move_history(item_id,actor_id,summary) VALUES(?,?,?)", id, owner, summary.String()); err != nil {
			return p, err
		}
	}
	return p, tx.commit()
}

type reach struct {
	ID, Owner int64
	Public    bool
	Named     []int64
}

// Seed the root with grants from its parent chain, then propagate only down the moved subtree.
func subtreeReach(ctx context.Context, tx *sql.Tx, id, parent int64) ([]reach, error) {
	rows, err := tx.QueryContext(ctx, ancestorCTE+`, tree(id) AS (
		SELECT ?2 UNION ALL SELECT i.id FROM items i JOIN tree t ON i.parent_id=t.id
	), grants(id,who) AS (
		SELECT ?2,coalesce(p.recipient_id,0) FROM ancestors a JOIN direct_permissions p ON p.item_id=a.id
		UNION SELECT t.id,coalesce(p.recipient_id,0) FROM tree t JOIN direct_permissions p ON p.item_id=t.id
		UNION SELECT i.id,g.who FROM grants g JOIN items i ON i.parent_id=g.id
	) SELECT i.id,i.owner_id,g.who FROM tree t JOIN items i ON i.id=t.id LEFT JOIN grants g ON g.id=i.id
	ORDER BY i.id,g.who`, parent, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []reach
	for rows.Next() {
		var item, owner int64
		var who sql.NullInt64
		if err := rows.Scan(&item, &owner, &who); err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].ID != item {
			result = append(result, reach{ID: item, Owner: owner})
		}
		r := &result[len(result)-1]
		if who.Valid {
			if who.Int64 == 0 {
				r.Public = true
			} else {
				r.Named = append(r.Named, who.Int64)
			}
		}
	}
	return result, rows.Err()
}

func (r reach) allows(id int64) bool {
	if id == 0 {
		return r.Public
	}
	_, named := slices.BinarySearch(r.Named, id)
	return r.Public || id == r.Owner || named
}
