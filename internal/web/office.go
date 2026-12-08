package web

import (
	"database/sql"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"filesharing/internal/accounts"
)

func (s application) download(w http.ResponseWriter, r *http.Request, user accounts.Account) {
	s.serveFile(w, r, user, false)
}

// preview shows an image inside the page after the same permission check as a
// download. Only raster formats browsers decode safely are served inline;
// SVG is excluded because it can carry script.
func (s application) preview(w http.ResponseWriter, r *http.Request, user accounts.Account) {
	s.serveFile(w, r, user, true)
}

func (s application) serveFile(w http.ResponseWriter, r *http.Request, user accounts.Account, inline bool) {
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	key, name, err := s.DownloadInfo(r.Context(), user.ID, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	file, err := os.Open(filepath.Join(s.FilesDir, key))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		serverError(w, err)
		return
	}
	// A resumed download (Range not starting at 0) and HEAD are not counted again.
	if r.Method == http.MethodGet {
		rng := r.Header.Get("Range")
		if rng == "" || strings.HasPrefix(rng, "bytes=0-") {
			kind := "download"
			if inline {
				kind = "view"
			}
			if !(inline && r.URL.Query().Get("sumber") == "detail") {
				if err := s.RecordEvent(r.Context(), id, user.ID, kind); err != nil {
					serverError(w, err)
					return
				}
			}
		}
	}
	if inline {
		kind := previewType(name)
		if kind == "" {
			http.Error(w, "Pratinjau hanya tersedia untuk gambar.", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeContent(w, r, name, info.ModTime(), file)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func (s application) adminPage(w http.ResponseWriter, r *http.Request, user accounts.Account) {
	data := page{User: user}
	data.ResetID, _ = strconv.ParseInt(r.URL.Query().Get("reset"), 10, 64)
	if r.URL.Query().Get("baru") == "1" {
		data.Notice = "baru"
		data.Cert = s.opts.Authority != nil
	}
	s.employeeList(w, r, http.StatusOK, data)
}

func (s application) employeeList(w http.ResponseWriter, r *http.Request, status int, data page) {
	data.DefaultPassword = accounts.DefaultPassword
	rows, err := s.DB.QueryContext(r.Context(), "SELECT id,username,display_name,active,must_change_password FROM accounts WHERE role='employee' ORDER BY display_name,username")
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var a accounts.Account
		if err := rows.Scan(&a.ID, &a.Username, &a.Name, &a.Active, &a.MustChange); err != nil {
			serverError(w, err)
			return
		}
		data.Employees = append(data.Employees, a)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	render(w, status, "admin.html", data)
}

func (s application) createEmployee(w http.ResponseWriter, r *http.Request, user accounts.Account) {
	if !readForm(w, r) {
		return
	}
	username, name := r.PostForm.Get("username"), r.PostForm.Get("name")
	err := accounts.CreateEmployee(r.Context(), s.DB, username, name, r.PostForm.Get("password"))
	if errors.Is(err, accounts.ErrInput) || errors.Is(err, accounts.ErrTaken) {
		s.employeeList(w, r, http.StatusBadRequest, page{User: user, Username: username, Name: name, Error: err.Error()})
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/admin/akun", http.StatusSeeOther)
}

func (s application) deactivate(w http.ResponseWriter, r *http.Request, _ accounts.Account) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = accounts.Deactivate(r.Context(), s.DB, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/admin/akun", http.StatusSeeOther)
}
