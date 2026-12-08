package accounts

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// DefaultPassword is the temporary password an admin gives a new or reset
// employee account. It only opens the change-password page.
const DefaultPassword = "admin12345"

var (
	ErrCurrentPassword = errors.New("kata sandi saat ini salah")
	ErrNotEmployee     = errors.New("akun pegawai tidak ditemukan")
)

// PasswordError explains why a new password was refused.
type PasswordError struct{ Reason string }

func (e PasswordError) Error() string { return e.Reason }

var commonPasswords = []string{"password", "sandi", "admin", "qwerty", "123456", "654321", "abcdef", "kantor", "rahasia", "berkas"}

// CheckNewPassword applies the rules for a password an employee chooses.
func CheckNewPassword(username, password string) error {
	lower := strings.ToLower(password)
	distinct := map[rune]bool{}
	for _, r := range lower {
		distinct[r] = true
	}
	switch {
	case utf8.RuneCountInString(password) < 12:
		return PasswordError{"Kata sandi baru minimal 12 karakter."}
	case len(password) > 72:
		return PasswordError{"Kata sandi baru maksimal 72 byte."}
	case len(username) >= 3 && strings.Contains(lower, strings.ToLower(username)):
		return PasswordError{"Kata sandi tidak boleh memuat nama pengguna."}
	case strings.Contains(lower, DefaultPassword):
		return PasswordError{"Kata sandi tidak boleh memuat sandi awal dari admin."}
	case len(distinct) < 6:
		return PasswordError{"Kata sandi terlalu berulang. Gunakan lebih banyak karakter berbeda."}
	}
	hits := 0
	for _, word := range commonPasswords {
		if strings.Contains(lower, word) {
			hits += len(word)
		}
	}
	if hits*2 >= utf8.RuneCountInString(password) {
		return PasswordError{"Kata sandi terlalu mudah ditebak. Hindari kata umum seperti password, admin, atau 123456."}
	}
	return nil
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// CreateEmployee adds an employee whose admin-given password must be changed
// at the first login. An empty password means DefaultPassword.
func CreateEmployee(ctx context.Context, db *sql.DB, username, name, password string) error {
	if password == "" {
		password = DefaultPassword
	}
	username, name = strings.TrimSpace(username), strings.TrimSpace(name)
	if !validUsername.MatchString(username) || name == "" || utf8.RuneCountInString(name) > 120 ||
		utf8.RuneCountInString(password) < 8 || len(password) > 72 {
		return ErrInput
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, `INSERT INTO accounts(username,display_name,password_hash,role,must_change_password)
		VALUES(?,?,?,'employee',1) ON CONFLICT(username) DO NOTHING`, username, name, hash)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrTaken
	}
	return nil
}

func checkCurrent(ctx context.Context, tx *sql.Tx, id int64, current string) (string, error) {
	var username, hash string
	err := tx.QueryRowContext(ctx, "SELECT username,password_hash FROM accounts WHERE id=? AND active=1", id).Scan(&username, &hash)
	if err != nil {
		return "", err
	}
	if len(current) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
		return "", ErrCurrentPassword
	}
	return username, nil
}

// ChangePassword replaces the account's own password after checking the
// current one, clears the change requirement, and signs out every other
// session. The session identified by keepToken stays valid.
func ChangePassword(ctx context.Context, db *sql.DB, id int64, current, next, keepToken string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	username, err := checkCurrent(ctx, tx, id, current)
	if err != nil {
		return err
	}
	if err := CheckNewPassword(username, next); err != nil {
		return err
	}
	if next == current {
		return PasswordError{"Kata sandi baru harus berbeda dari kata sandi saat ini."}
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET password_hash=?,must_change_password=0 WHERE id=?", hash, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id=? AND token_hash<>?", id, digest(keepToken)); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetToDefault sets an employee's password back to DefaultPassword, requires
// a change at the next login, and signs out all of the employee's sessions.
func ResetToDefault(ctx context.Context, db *sql.DB, id int64) error {
	hash, err := hashPassword(DefaultPassword)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE accounts SET password_hash=?,must_change_password=1 WHERE id=? AND role='employee'", hash, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotEmployee
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// Rename changes the display name shown to other employees.
func Rename(ctx context.Context, db *sql.DB, id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return ErrInput
	}
	_, err := db.ExecContext(ctx, "UPDATE accounts SET display_name=? WHERE id=?", name, id)
	return err
}

// ChangeUsername changes the login name after checking the current password.
func ChangeUsername(ctx context.Context, db *sql.DB, id int64, current, username string) error {
	username = strings.TrimSpace(username)
	if !validUsername.MatchString(username) {
		return ErrInput
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := checkCurrent(ctx, tx, id, current); err != nil {
		return err
	}
	var taken bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM accounts WHERE username=? AND id<>?)", username, id).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return ErrTaken
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET username=? WHERE id=?", username, id); err != nil {
		return err
	}
	return tx.Commit()
}
