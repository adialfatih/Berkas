package web

import (
	"context"
	"errors"
	"net/http"

	"filesharing/internal/accounts"
	"filesharing/internal/mandiri"
)

// Options turns on what the standalone mode adds to the office application.
type Options struct {
	// Authority is the PEM certificate PCs must trust; it enables the
	// certificate downloads.
	Authority []byte
	// Address is the HTTPS address of this server, e.g. https://192.168.1.10:8096.
	Address string
	// Setup lets the first admin be created in the browser of the server PC.
	Setup bool
}

type setupPage struct {
	Allowed                 bool
	Name, Username, Address string
}

func (s application) hasAdmin(ctx context.Context) (bool, error) {
	var exists bool
	err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM accounts WHERE role='admin')").Scan(&exists)
	return exists, err
}

// needsSetup reports whether the first admin still has to be created here.
func (s application) needsSetup(r *http.Request) bool {
	if !s.opts.Setup {
		return false
	}
	exists, err := s.hasAdmin(r.Context())
	return err == nil && !exists
}

func (s application) setupData(r *http.Request) setupPage {
	return setupPage{Allowed: s.opts.Setup && mandiri.IsLocal(r.RemoteAddr), Address: s.opts.Address}
}

func (s application) setupPage(w http.ResponseWriter, r *http.Request) {
	if exists, err := s.hasAdmin(r.Context()); err != nil {
		serverError(w, err)
		return
	} else if exists {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	status := http.StatusOK
	data := s.setupData(r)
	if !data.Allowed {
		status = http.StatusForbidden
	}
	render(w, status, "setup.html", page{Setup: data})
}

func (s application) setup(w http.ResponseWriter, r *http.Request) {
	data := s.setupData(r)
	if !data.Allowed {
		render(w, http.StatusForbidden, "setup.html", page{Setup: data})
		return
	}
	if !readForm(w, r) {
		return
	}
	data.Name, data.Username = r.PostForm.Get("name"), r.PostForm.Get("username")
	password := r.PostForm.Get("password")
	fail := func(status int, message string) {
		render(w, status, "setup.html", page{Setup: data, Error: message})
	}
	if password != r.PostForm.Get("confirm") {
		fail(http.StatusBadRequest, "Konfirmasi kata sandi belum sama.")
		return
	}
	if err := accounts.CheckNewPassword(data.Username, password); err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}
	err := accounts.Create(r.Context(), s.DB, data.Username, data.Name, password, true)
	switch {
	case errors.Is(err, accounts.ErrAdminExists):
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case errors.Is(err, accounts.ErrInput):
		fail(http.StatusBadRequest, "Isi nama lengkap, dan nama pengguna tanpa spasi (huruf, angka, titik, garis bawah, atau tanda hubung).")
		return
	case err != nil:
		serverError(w, err)
		return
	}
	token, err := accounts.Login(r.Context(), s.DB, data.Username, password)
	if err != nil {
		serverError(w, err)
		return
	}
	setCookie(w, r, token, int(accounts.SessionLifetime.Seconds()))
	http.Redirect(w, r, "/admin/akun?baru=1", http.StatusSeeOther)
}

func (s application) certificateInstaller(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="pasang-sertifikat-berkas.bat"`)
	w.Write(mandiri.InstallerBat(s.opts.Authority, s.opts.Address))
}

func (s application) certificateFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="sertifikat-berkas-kantor.crt"`)
	w.Write(s.opts.Authority)
}
