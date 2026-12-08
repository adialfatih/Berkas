package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const SessionLifetime = 12 * time.Hour

var (
	ErrCredentials = errors.New("nama pengguna atau kata sandi salah")
	ErrInput       = errors.New("periksa nama pengguna, nama pegawai, dan panjang kata sandi")
	ErrTaken       = errors.New("nama pengguna sudah dipakai")
	ErrAdminExists = errors.New("admin pertama sudah dibuat")
	validUsername  = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
)

type Account struct {
	ID                   int64
	Username, Name, Role string
	Active, MustChange   bool
	// UsedBytes is filled per request for the sidebar storage meter.
	UsedBytes int64
	// Server is filled per request for admins: the sidebar resource meter.
	Server *ServerLoad
}

type ServerLoad struct {
	DiskUsed, DiskTotal, AllBytes int64
}

func RandomSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func Create(ctx context.Context, db *sql.DB, username, name, password string, firstAdmin bool) error {
	username, name = strings.TrimSpace(username), strings.TrimSpace(name)
	if !validUsername.MatchString(username) || name == "" || utf8.RuneCountInString(name) > 120 ||
		utf8.RuneCountInString(password) < 12 || len(password) > 72 {
		return ErrInput
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role := "employee"
	if firstAdmin {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM accounts WHERE role='admin')").Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrAdminExists
		}
		role = "admin"
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO accounts(username,display_name,password_hash,role)
		VALUES(?,?,?,?) ON CONFLICT(username) DO NOTHING`, username, name, string(hash), role)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrTaken
	}
	return tx.Commit()
}

func digest(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func Login(ctx context.Context, db *sql.DB, username, password string) (string, error) {
	var id int64
	var hash string
	err := db.QueryRowContext(ctx, "SELECT id,password_hash FROM accounts WHERE username=? AND active=1", strings.TrimSpace(username)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		// Use the same bcrypt cost for an unknown or inactive account.
		hash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
	} else if err != nil {
		return "", err
	}
	match := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if err != nil || match != nil || len(password) > 72 {
		return "", ErrCredentials
	}

	token, err := RandomSecret()
	if err != nil {
		return "", err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= unixepoch()"); err != nil {
		return "", err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO sessions(token_hash,account_id,expires_at)
		SELECT ?,id,unixepoch()+? FROM accounts WHERE id=? AND active=1 AND password_hash=?`,
		digest(token), int64(SessionLifetime/time.Second), id, hash)
	if err != nil {
		return "", err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrCredentials
	}
	return token, tx.Commit()
}

func Current(ctx context.Context, db *sql.DB, token string) (Account, error) {
	var a Account
	err := db.QueryRowContext(ctx, `SELECT a.id,a.username,a.display_name,a.role,a.active,a.must_change_password
		FROM accounts a JOIN sessions s ON s.account_id=a.id
		WHERE s.token_hash=? AND s.expires_at>unixepoch() AND a.active=1`, digest(token)).
		Scan(&a.ID, &a.Username, &a.Name, &a.Role, &a.Active, &a.MustChange)
	return a, err
}

func Logout(ctx context.Context, db *sql.DB, token string) error {
	_, err := db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash=?", digest(token))
	return err
}

func Deactivate(ctx context.Context, db *sql.DB, id int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE accounts SET active=0 WHERE id=? AND role='employee'", id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id=?", id); err != nil {
		return fmt.Errorf("mencabut sesi: %w", err)
	}
	return tx.Commit()
}

// List returns every account for local maintenance commands.
func List(ctx context.Context, db *sql.DB) ([]Account, error) {
	rows, err := db.QueryContext(ctx, "SELECT id,username,display_name,role,active,must_change_password FROM accounts ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Username, &a.Name, &a.Role, &a.Active, &a.MustChange); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// ResetPassword replaces the password and revokes the account's sessions in
// one transaction. It leaves the role, active flag, and files unchanged.
func ResetPassword(ctx context.Context, db *sql.DB, username, password string) error {
	if utf8.RuneCountInString(password) < 12 || len(password) > 72 {
		return ErrInput
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "UPDATE accounts SET password_hash=? WHERE username=? RETURNING id",
		string(hash), strings.TrimSpace(username)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("akun %q tidak ditemukan", username)
	} else if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}
