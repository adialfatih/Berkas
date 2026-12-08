package web

import (
	"net/http"

	"filesharing/internal/accounts"
)

func (s application) storagePage(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	files, folders, err := s.Usage(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	removed, err := s.RemovedByAdmin(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	render(w, http.StatusOK, "storage.html", page{User: u, Section: "penyimpanan", Storage: summarize(files, folders), Removed: removed})
}
