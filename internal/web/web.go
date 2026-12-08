package web

import (
	"embed"
	"filesharing/internal/foundation"
	"html/template"
	"net/http"
	"time"
)

//go:embed *.html assets/*
var ui embed.FS

var views = template.Must(template.New("").Funcs(viewFuncs).ParseFS(ui, "*.html"))

func Handler(store *foundation.Store) http.Handler { return HandlerWith(store, Options{}) }

func HandlerWith(store *foundation.Store, opts Options) http.Handler {
	s := application{store, opts}
	db := store.DB
	mux := http.NewServeMux()
	mux.Handle("GET /assets/", http.FileServerFS(ui))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		var version int
		ready := db.QueryRowContext(r.Context(), "PRAGMA user_version").Scan(&version) == nil && version == foundation.SchemaVersion
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if !ready {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		views.ExecuteTemplate(w, "index.html", struct {
			Ready, Cert, NeedSetup bool
			Checked, Address       string
		}{ready, opts.Authority != nil, ready && s.needsSetup(r), time.Now().UTC().Format(time.RFC3339), opts.Address})
	})
	mux.HandleFunc("GET /siapkan", s.setupPage)
	mux.HandleFunc("POST /siapkan", s.setup)
	if opts.Authority != nil {
		mux.HandleFunc("GET /sertifikat", s.certificateInstaller)
		mux.HandleFunc("GET /sertifikat.crt", s.certificateFile)
	}
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.protected(s.logout, false))
	mux.HandleFunc("GET /saya", s.protected(s.personal, false))
	mux.HandleFunc("POST /folder", s.protected(s.createFolder, false))
	mux.HandleFunc("POST /unggah", s.protected(s.upload, false))
	mux.HandleFunc("GET /item/{id}/atur", s.protected(s.manageItem, false))
	mux.HandleFunc("POST /item/{id}/nama", s.protected(s.renameItem, false))
	mux.HandleFunc("POST /item/{id}/pindah", s.protected(s.moveItem, false))
	mux.HandleFunc("GET /item/{id}/hapus", s.protected(s.previewDelete, false))
	mux.HandleFunc("POST /item/{id}/hapus", s.protected(s.deleteItem, false))
	for _, path := range []string{"GET /dibagikan", "GET /publik", "GET /cari"} {
		mux.HandleFunc(path, s.protected(s.library, false))
	}
	mux.HandleFunc("GET /item/{id}/akses", s.protected(s.detail, false))
	mux.HandleFunc("GET /item/{id}/bagikan", s.protected(s.sharing, false))
	mux.HandleFunc("POST /item/{id}/bagikan", s.protected(s.sharing, false))
	mux.HandleFunc("GET /file/{id}", s.protected(s.download, false))
	mux.HandleFunc("GET /file/{id}/lihat", s.protected(s.preview, false))
	mux.HandleFunc("GET /admin/akun", s.protected(s.adminPage, true))
	mux.HandleFunc("POST /admin/akun", s.protected(s.createEmployee, true))
	mux.HandleFunc("POST /admin/akun/{id}/nonaktif", s.protected(s.deactivate, true))
	mux.HandleFunc("POST /admin/akun/{id}/reset", s.protected(s.resetPassword, true))
	mux.HandleFunc("GET /akun", s.protected(s.accountPage, false))
	mux.HandleFunc("GET /penyimpanan", s.protected(s.storagePage, false))
	mux.HandleFunc("GET /admin/file", s.protected(s.monitorFiles, true))
	mux.HandleFunc("GET /admin/file/hapus", s.protected(s.confirmAdminRemoval, true))
	mux.HandleFunc("POST /admin/file/hapus", s.protected(s.adminRemoveFiles, true))
	mux.HandleFunc("POST /akun/nama", s.protected(s.renameAccount, false))
	mux.HandleFunc("POST /akun/username", s.protected(s.changeUsername, false))
	mux.HandleFunc("POST /akun/sandi", s.protected(s.changePassword, false))
	return secureRequests(mux)
}
