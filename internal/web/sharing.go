package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
)

func (s application) library(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	scope, title := "semua", "Cari file dan folder"
	switch r.URL.Path {
	case "/dibagikan":
		scope, title = "dibagikan", "Dibagikan ke Saya"
	case "/publik":
		scope, title = "publik", "Publik Kantor"
	case "/cari":
		if r.URL.Query().Get("scope") == "saya" {
			scope, title = "saya", "Cari di File Saya"
		}
	}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	data := page{User: u, Scope: scope, Title: title, Term: term, Action: r.URL.Path}
	if term != "" || scope == "dibagikan" || scope == "publik" {
		var err error
		data.Results, err = s.Library(r.Context(), u.ID, scope, term)
		if err != nil {
			itemError(w, r, err)
			return
		}
		data.Searched = true
	}
	render(w, 200, "library.html", data)
}

func (s application) detail(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	d, err := s.Detail(r.Context(), u.ID, id)
	if err != nil {
		itemError(w, r, err)
		return
	}
	data := page{User: u, Detail: d}
	if d.Kind == "file" {
		// Opening the details counts as viewing, except for the owner checking their own file.
		if d.OwnerID != u.ID {
			if err := s.RecordEvent(r.Context(), d.ID, u.ID, "view"); err != nil {
				serverError(w, err)
				return
			}
		} else {
			if data.Activity, err = s.Activity(r.Context(), u.ID, d.ID); err != nil {
				serverError(w, err)
				return
			}
		}
	}
	render(w, 200, "access.html", data)
}

func (s application) sharing(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	id, err := folderID(r.PathValue("id"))
	if err != nil {
		itemError(w, r, err)
		return
	}
	if r.Method == http.MethodGet {
		form, err := s.ShareForm(r.Context(), u.ID, id)
		if err != nil {
			itemError(w, r, err)
			return
		}
		render(w, 200, "share.html", page{User: u, Sharing: form})
		return
	}
	if !readForm(w, r) {
		return
	}
	var ids []int64
	for _, value := range r.PostForm["recipient"] {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 {
			itemError(w, r, foundation.ErrRecipient)
			return
		}
		ids = append(ids, n)
	}
	var confirm *string
	if r.PostForm.Has("stamp") {
		v := r.PostForm.Get("stamp")
		confirm = &v
	}
	form, err := s.Share(r.Context(), u.ID, id, ids, r.PostForm.Get("baseline"), confirm)
	if errors.Is(err, foundation.ErrAccessChanged) || errors.Is(err, foundation.ErrRecipient) {
		render(w, http.StatusConflict, "share.html", page{User: u, Sharing: form, Error: "Daftar atau jangkauan penerima berubah. Periksa pilihan terbaru dan tinjau kembali."})
		return
	}
	if err != nil {
		itemError(w, r, err)
		return
	}
	if confirm == nil {
		render(w, 200, "share-review.html", page{User: u, Sharing: form})
		return
	}
	http.Redirect(w, r, "/item/"+strconv.FormatInt(id, 10)+"/akses", http.StatusSeeOther)
}
