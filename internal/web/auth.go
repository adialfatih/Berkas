package web

import (
	"database/sql"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"

	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
)

type application struct {
	*foundation.Store
	opts Options
}

type page struct {
	Title, Scope, Term, Action string
	Searched                   bool
	Results                    []foundation.ListedItem
	Detail                     foundation.Access
	Sharing                    foundation.Sharing
	Move                       foundation.MoveReview
	User                       accounts.Account
	Error, Username, Name      string
	Employees                  []accounts.Account
	Files, Destinations        []foundation.Item
	Current                    foundation.Item
	Removal                    foundation.Removal
	Path                       []foundation.Item
	Section, Notice, Form      string
	DefaultPassword            string
	ResetID                    int64
	Storage                    storageSummary
	Activity                   foundation.FileActivity
	Monitor                    monitorPage
	Removed                    []foundation.RemovedFile
	Setup                      setupPage
	// Cert is set when this server offers its certificate for download.
	Cert bool
}

func render(w http.ResponseWriter, status int, view string, data page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if data.Section == "" {
		data.Section = sectionOf(view, data.Scope)
	}
	if err := views.ExecuteTemplate(w, view, data); err != nil {
		log.Printf("template %s: %v", view, err)
	}
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("permintaan gagal: %v", err)
	http.Error(w, "Layanan sedang terganggu.", http.StatusInternalServerError)
}

// Local development uses HTTP on loopback. The office origin uses HTTPS,
// including when Nginx forwards its request over a local connection.
func secureOrigin(r *http.Request) bool {
	host := (&url.URL{Host: r.Host}).Hostname()
	return r.TLS != nil || !(strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback())
}

func secureRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; form-action 'self'; object-src 'none'; base-uri 'none'")
		if r.Method == http.MethodPost {
			origin := r.Header.Get("Origin")
			if origin == "" {
				origin = r.Referer()
			}
			u, err := url.Parse(origin)
			scheme := "http"
			if secureOrigin(r) {
				scheme = "https"
			}
			if err != nil || u.User != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "Asal formulir tidak sesuai.", http.StatusForbidden)
				return
			}

		}
		next.ServeHTTP(w, r)
	})
}

func readForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulir tidak valid.", http.StatusBadRequest)
		return false
	}
	return true
}

const cookieName = "berkas_sesi"

func setCookie(w http.ResponseWriter, r *http.Request, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: age, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: secureOrigin(r)})
}

type authenticatedHandler func(http.ResponseWriter, *http.Request, accounts.Account)

func (s application) protected(next authenticatedHandler, admin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		var user accounts.Account
		if err == nil {
			user, err = accounts.Current(r.Context(), s.DB, cookie.Value)
		}
		if errors.Is(err, http.ErrNoCookie) || errors.Is(err, sql.ErrNoRows) {
			if cookie != nil {
				setCookie(w, r, "", -1)
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		if user.UsedBytes, err = s.UsedBytes(r.Context(), user.ID); err != nil {
			serverError(w, err)
			return
		}
		if user.Role == "admin" {
			if user.Server, err = s.serverLoad(r); err != nil {
				serverError(w, err)
				return
			}
		}
		if user.MustChange && !passwordChangeRoutes[r.URL.Path] {
			http.Redirect(w, r, "/akun", http.StatusSeeOther)
			return
		}
		if admin && user.Role != "admin" {
			http.Error(w, "Halaman ini khusus admin.", http.StatusForbidden)
			return
		}
		next(w, r, user)
	}
}

func (s application) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.needsSetup(r) {
		http.Redirect(w, r, "/siapkan", http.StatusSeeOther)
		return
	}
	render(w, http.StatusOK, "login.html", page{Cert: s.opts.Authority != nil})
}

func (s application) login(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r) {
		return
	}
	username := r.PostForm.Get("username")
	token, err := accounts.Login(r.Context(), s.DB, username, r.PostForm.Get("password"))
	if errors.Is(err, accounts.ErrCredentials) {
		render(w, http.StatusUnauthorized, "login.html", page{Username: username, Error: "Nama pengguna atau kata sandi salah.", Cert: s.opts.Authority != nil})
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	setCookie(w, r, token, int(accounts.SessionLifetime.Seconds()))
	http.Redirect(w, r, "/saya", http.StatusSeeOther)
}

func (s application) logout(w http.ResponseWriter, r *http.Request, _ accounts.Account) {
	cookie, _ := r.Cookie(cookieName)
	if err := accounts.Logout(r.Context(), s.DB, cookie.Value); err != nil {
		serverError(w, err)
		return
	}
	setCookie(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
