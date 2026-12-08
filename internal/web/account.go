package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"filesharing/internal/accounts"
)

// While an account still uses a password from the admin, only these routes
// are open. Every other page redirects to the change-password page.
var passwordChangeRoutes = map[string]bool{"/akun": true, "/akun/sandi": true, "/logout": true}

var accountNotices = map[string]string{
	"nama":     "Nama berhasil diganti.",
	"username": "Nama pengguna berhasil diganti. Gunakan nama baru saat login berikutnya.",
	"sandi":    "Kata sandi berhasil diganti. Sesi di perangkat lain telah dikeluarkan.",
}

func (s application) accountPage(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	render(w, http.StatusOK, "account.html", page{User: u, Section: "akun", DefaultPassword: accounts.DefaultPassword, Notice: accountNotices[r.URL.Query().Get("ok")]})
}

func (s application) accountError(w http.ResponseWriter, u accounts.Account, form, message string, data page) {
	data.User, data.Section, data.Form, data.Error, data.DefaultPassword = u, "akun", form, message, accounts.DefaultPassword
	render(w, http.StatusBadRequest, "account.html", data)
}

func (s application) renameAccount(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	name := r.PostForm.Get("name")
	if err := accounts.Rename(r.Context(), s.DB, u.ID, name); errors.Is(err, accounts.ErrInput) {
		s.accountError(w, u, "nama", "Nama wajib diisi, maksimal 120 karakter.", page{Name: name})
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/akun?ok=nama", http.StatusSeeOther)
}

func (s application) changeUsername(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	username := r.PostForm.Get("username")
	err := accounts.ChangeUsername(r.Context(), s.DB, u.ID, r.PostForm.Get("current"), username)
	message := ""
	switch {
	case errors.Is(err, accounts.ErrInput):
		message = "Gunakan 1–64 karakter: huruf A–Z, angka, titik, garis bawah, atau tanda hubung."
	case errors.Is(err, accounts.ErrTaken):
		message = "Nama pengguna sudah dipakai akun lain."
	case errors.Is(err, accounts.ErrCurrentPassword):
		message = "Kata sandi saat ini salah."
	case err != nil:
		serverError(w, err)
		return
	}
	if message != "" {
		s.accountError(w, u, "username", message, page{Username: username})
		return
	}
	http.Redirect(w, r, "/akun?ok=username", http.StatusSeeOther)
}

func (s application) changePassword(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	next := r.PostForm.Get("password")
	if next != r.PostForm.Get("confirm") {
		s.accountError(w, u, "sandi", "Konfirmasi kata sandi tidak sama dengan kata sandi baru.", page{})
		return
	}
	cookie, _ := r.Cookie(cookieName)
	err := accounts.ChangePassword(r.Context(), s.DB, u.ID, r.PostForm.Get("current"), next, cookie.Value)
	var weak accounts.PasswordError
	switch {
	case errors.As(err, &weak):
		s.accountError(w, u, "sandi", weak.Reason, page{})
		return
	case errors.Is(err, accounts.ErrCurrentPassword):
		s.accountError(w, u, "sandi", "Kata sandi saat ini salah.", page{})
		return
	case err != nil:
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/akun?ok=sandi", http.StatusSeeOther)
}

func (s application) resetPassword(w http.ResponseWriter, r *http.Request, admin accounts.Account) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = accounts.ResetToDefault(r.Context(), s.DB, id)
	if errors.Is(err, accounts.ErrNotEmployee) || errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/admin/akun?reset="+strconv.FormatInt(id, 10), http.StatusSeeOther)
}
