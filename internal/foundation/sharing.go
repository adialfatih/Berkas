package foundation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var (
	ErrAccessChanged = errors.New("Jangkauan akses berubah. Buka kembali pratinjau sebelum menyimpan.")
	ErrRecipient     = errors.New("Penerima tidak tersedia.")
)

type Recipient struct {
	ID               int64
	Name             string
	Selected, Active bool
}

type Sharing struct {
	Item              Item
	Options, Selected []Recipient
	Inherited         []string
	Files             int
	Baseline, Stamp   string
}

func fingerprint(values ...any) string {
	h := sha256.New()
	// Callers pass only scalar values, slices, and structs containing those types.
	json.NewEncoder(h).Encode(values)
	return hex.EncodeToString(h.Sum(nil))
}

func shareForm(ctx context.Context, tx *sql.Tx, owner, id int64) (Sharing, error) {
	var form Sharing
	item, err := owned(ctx, tx, owner, id)
	if err != nil {
		return form, err
	}
	form.Item = item
	rows, err := tx.QueryContext(ctx, `SELECT 0,'Semua pegawai',1,EXISTS(SELECT 1 FROM direct_permissions WHERE item_id=?1 AND recipient_id IS NULL)
		UNION ALL SELECT a.id,a.display_name||' ('||a.username||')',a.active,p.item_id IS NOT NULL
		FROM accounts a LEFT JOIN direct_permissions p ON p.item_id=?1 AND p.recipient_id=a.id
		WHERE a.id<>?2 AND (a.active=1 OR p.item_id IS NOT NULL) ORDER BY 1`, id, owner)
	if err != nil {
		return form, err
	}
	var current []int64
	for rows.Next() {
		var r Recipient
		if err := rows.Scan(&r.ID, &r.Name, &r.Active, &r.Selected); err != nil {
			rows.Close()
			return form, err
		}
		form.Options = append(form.Options, r)
		if r.Selected {
			current = append(current, r.ID)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return form, err
	}
	form.Baseline = fingerprint(id, current)
	rows, err = tx.QueryContext(ctx, ancestorCTE+`SELECT DISTINCT coalesce(a.display_name||' ('||a.username||')','Semua pegawai')
		FROM ancestors JOIN direct_permissions p ON p.item_id=ancestors.id LEFT JOIN accounts a ON a.id=p.recipient_id
		WHERE ancestors.id<>?1 AND (p.recipient_id IS NULL OR a.active=1) ORDER BY 1`, id)
	if err != nil {
		return form, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return form, err
		}
		form.Inherited = append(form.Inherited, name)
	}
	return form, rows.Err()
}

func (s *Store) ShareForm(ctx context.Context, owner, id int64) (Sharing, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Sharing{}, err
	}
	defer tx.Rollback()
	return shareForm(ctx, tx, owner, id)
}

// A nil confirmation requests a preview. Saving recomputes that preview inside
// the same transaction as the grants and their audit records.
func (s *Store) Share(ctx context.Context, owner, id int64, requested []int64, baseline string, confirm *string) (Sharing, error) {
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return Sharing{}, err
	}
	defer tx.close()
	form, err := shareForm(ctx, tx.Tx, owner, id)
	if err != nil {
		return form, err
	}
	if baseline != form.Baseline {
		return form, ErrAccessChanged
	}
	wanted := make(map[int64]bool, len(requested))
	for _, r := range requested {
		wanted[r] = true
	}
	for _, option := range form.Options {
		if wanted[option.ID] && (option.Active || option.Selected) {
			form.Selected = append(form.Selected, option)
		}
	}
	if len(form.Selected) != len(wanted) {
		return form, ErrRecipient
	}
	tree, members, err := inspectRemoval(ctx, tx.Tx, owner, id)
	if err != nil {
		return form, err
	}
	for _, m := range members {
		if m.key != "" {
			form.Files++
		}
	}
	form.Stamp = fingerprint(form.Baseline, tree.Stamp, form.Selected, form.Inherited)
	if confirm == nil {
		return form, nil
	}
	if *confirm != form.Stamp {
		return form, ErrAccessChanged
	}
	for _, r := range form.Options {
		if wanted[r.ID] == r.Selected {
			continue
		}
		action := "revoke"
		if wanted[r.ID] {
			action = "grant"
			_, err = tx.ExecContext(ctx, "INSERT INTO direct_permissions(item_id,recipient_id) VALUES(?,nullif(?,0))", id, r.ID)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM direct_permissions WHERE item_id=? AND recipient_id IS nullif(?,0)", id, r.ID)
		}
		if err != nil {
			return form, err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO access_history(item_id,actor_id,recipient_id,action) VALUES(?,?,nullif(?,0),?)", id, owner, r.ID, action)
		if err != nil {
			return form, err
		}
	}
	return form, tx.commit()
}
