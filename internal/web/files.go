package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"syscall"

	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func folderID(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		return 0, sql.ErrNoRows
	}
	return id, nil
}

func itemError(w http.ResponseWriter, r *http.Request, err error) {
	var dbErr *sqlite.Error
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, foundation.ErrAccessChanged), errors.Is(err, foundation.ErrConflict), errors.Is(err, foundation.ErrChanged), errors.Is(err, foundation.ErrCycle):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, foundation.ErrQuota):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
	case errors.Is(err, foundation.ErrMixed):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, foundation.ErrRecipient), errors.Is(err, foundation.ErrIncomplete), errors.Is(err, foundation.ErrName), errors.Is(err, foundation.ErrUploadID):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT), errors.As(err, &dbErr) && dbErr.Code() == sqlite3.SQLITE_FULL:
		http.Error(w, "Ruang penyimpanan penuh.", http.StatusInsufficientStorage)
	default:
		serverError(w, err)
	}
}

func backToFolder(w http.ResponseWriter, r *http.Request, folder int64) {
	path := "/saya"
	if folder != 0 {
		path += "?folder=" + strconv.FormatInt(folder, 10)
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

func (s application) personal(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	id, err := folderID(r.URL.Query().Get("folder"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	data := page{User: u}
	if id != 0 {
		data.Current, err = s.Owned(r.Context(), u.ID, id)
		if err != nil {
			itemError(w, r, err)
			return
		}
		if data.Current.Kind != "folder" {
			http.NotFound(w, r)
			return
		}
		if data.Path, err = s.Path(r.Context(), u.ID, id); err != nil {
			itemError(w, r, err)
			return
		}
	}
	data.Files, err = s.Children(r.Context(), u.ID, id)
	if err != nil {
		itemError(w, r, err)
		return
	}
	render(w, 200, "personal.html", data)
}

func (s application) createFolder(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	parent, err := folderID(r.PostForm.Get("folder"))
	importing := r.PostForm.Get("import") == "1"
	if err == nil {
		err = s.MakeFolder(r.Context(), u.ID, parent, r.PostForm.Get("name"), importing)
	}
	if err != nil {
		itemError(w, r, err)
		return
	}
	if importing {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	backToFolder(w, r, parent)
}

func (s application) upload(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	q := r.URL.Query()
	parent, err := folderID(q.Get("folder"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	size, err := strconv.ParseInt(r.Header.Get("X-File-Size"), 10, 64)
	if err != nil || size < 0 || (r.ContentLength >= 0 && r.ContentLength != size) {
		itemError(w, r, foundation.ErrIncomplete)
		return
	}
	err = s.Upload(r.Context(), u.ID, parent, q.Get("path"), r.Header.Get("X-Upload-ID"), size, r.Body)
	if err != nil {
		itemError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s application) manageItem(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	item, err := s.Owned(r.Context(), u.ID, id)
	if err != nil {
		itemError(w, r, err)
		return
	}
	dirs, err := s.Destinations(r.Context(), u.ID, id)
	if err != nil {
		itemError(w, r, err)
		return
	}
	render(w, 200, "manage.html", page{User: u, Current: item, Destinations: dirs})
}

func (s application) renameItem(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	parent, err := s.Rename(r.Context(), u.ID, id, r.PostForm.Get("name"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	backToFolder(w, r, parent)
}

func (s application) moveItem(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	if !r.PostForm.Has("folder") {
		http.Error(w, "Pilih folder tujuan.", 400)
		return
	}
	target, err := folderID(r.PostForm.Get("folder"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	var confirm *string
	if r.PostForm.Has("stamp") {
		v := r.PostForm.Get("stamp")
		confirm = &v
	}
	preview, err := s.Move(r.Context(), u.ID, id, target, confirm)
	if err != nil {
		itemError(w, r, err)
		return
	}
	if len(preview.Changes) > 0 && confirm == nil {
		render(w, 200, "move-review.html", page{User: u, Move: preview})
		return
	}
	backToFolder(w, r, target)
}

func (s application) previewDelete(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	preview, err := s.PreviewRemoval(r.Context(), u.ID, id)
	if err != nil {
		itemError(w, r, err)
		return
	}
	render(w, 200, "remove.html", page{User: u, Removal: preview})
}

func (s application) deleteItem(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if !readForm(w, r) {
		return
	}
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	parent, err := s.Remove(r.Context(), u.ID, id, r.PostForm.Get("stamp"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	backToFolder(w, r, parent)
}
