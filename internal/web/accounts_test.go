package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
	"golang.org/x/crypto/bcrypt"
)

func TestOfficeAccountsAndSessions(t *testing.T) {
	store, err := foundation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	const password = "Sandi untuk pengujian"
	ctx := context.Background()
	if err := accounts.Create(ctx, store.DB, "admin", "Admin", password, true); err != nil {
		t.Fatal(err)
	}
	if err := accounts.Create(ctx, store.DB, "admin2", "Admin 2", password, true); !errors.Is(err, accounts.ErrAdminExists) {
		t.Fatal("inisialisasi admin kedua:", err)
	}

	h := Handler(store)
	const origin = "https://192.168.200.5:8096"
	request := func(method, path string, cookie *http.Cookie, form url.Values, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: HTTP %d, ingin %d", method, path, w.Code, status)
		}
		return w
	}
	login := func(username string) *http.Cookie {
		t.Helper()
		w := request("POST", "/login", nil, url.Values{"username": {username}, "password": {password}}, 303)
		cs := w.Result().Cookies()
		if len(cs) != 1 || cs[0].Name != cookieName || !cs[0].HttpOnly || !cs[0].Secure || cs[0].SameSite != http.SameSiteStrictMode || cs[0].MaxAge != 43200 {
			t.Fatal("cookie sesi tidak sesuai")
		}
		return cs[0]
	}
	admin := login("admin")
	for _, username := range []string{"rina", "budi"} {
		form := url.Values{"username": {username}, "name": {strings.ToUpper(username)}, "password": {password}}
		request("POST", "/admin/akun", admin, form, 303)
	}
	request("POST", "/admin/akun", admin, url.Values{"username": {"RINA"}, "name": {"Duplikat"}, "password": {password}}, 400)
	memberList := request("GET", "/admin/akun", admin, nil, 200).Body.String()
	if !strings.Contains(memberList, "RINA") || !strings.Contains(memberList, "BUDI") {
		t.Fatal("pegawai tidak terdaftar")
	}
	// Akun buatan admin wajib ganti sandi; alur itu diuji di TestForcedPasswordChange.
	if _, err := store.DB.Exec("UPDATE accounts SET must_change_password=0 WHERE role='employee'"); err != nil {
		t.Fatal(err)
	}
	rina, budi := login("rina"), login("budi")
	var rinaID int64
	var hash string
	if err := store.DB.QueryRow("SELECT id,password_hash FROM accounts WHERE username='rina'").Scan(&rinaID, &hash); err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		t.Fatal("hash kata sandi:", err)
	}
	if _, err := store.DB.Exec(`INSERT INTO items(id,owner_id,kind,name,original_name,storage_id,size_bytes)
		VALUES (20,?,'file','uji.txt','uji.txt','0123456789abcdef0123456789abcdef',3)`, rinaID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.FilesDir, "0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(path, []byte("isi"), 0600); err != nil {
		t.Fatal(err)
	}

	if body := request("GET", "/saya", rina, nil, 200).Body.String(); !strings.Contains(body, "uji.txt") {
		t.Fatal("file milik sendiri tidak terlihat")
	}
	if got := request("GET", "/file/20", rina, nil, 200).Body.String(); got != "isi" {
		t.Fatal("isi file berbeda")
	}
	for _, other := range []*http.Cookie{admin, budi} {
		if body := request("GET", "/saya", other, nil, 200).Body.String(); strings.Contains(body, "uji.txt") {
			t.Fatal("nama file akun lain terlihat")
		}
		request("GET", "/file/20", other, nil, 404)
	}
	deactivate := "/admin/akun/" + strconv.FormatInt(rinaID, 10) + "/nonaktif"
	request("GET", "/admin/akun", budi, nil, 403)
	request("POST", deactivate, budi, nil, 403)
	request("GET", "/file/20", nil, nil, 303)
	request("POST", "/logout", rina, nil, 303)
	for _, route := range []string{"/saya", "/file/20"} {
		if w := request("GET", route, rina, nil, 303); w.Header().Get("Location") != "/login" {
			t.Fatal("sesi logout diterima")
		}
	}

	pc1, pc2 := login("rina"), login("rina")
	request("POST", deactivate, admin, nil, 303)
	for _, old := range []*http.Cookie{pc1, pc2} {
		request("GET", "/saya", old, nil, 303)
		request("GET", "/file/20", old, nil, 303)
	}
	request("POST", "/login", nil, url.Values{"username": {"rina"}, "password": {password}}, 401)
	request("POST", "/login", nil, url.Values{"username": {"budi"}, "password": {"keliru"}}, 401)
	var count, owner int64
	err = store.DB.QueryRow("SELECT owner_id,(SELECT count(*) FROM sessions WHERE account_id=?) FROM items WHERE id=20", rinaID).Scan(&owner, &count)
	if err != nil || owner != rinaID || count != 0 {
		t.Fatalf("pemilik=%d sesi=%d err=%v", owner, count, err)
	}
	if body, err := os.ReadFile(path); err != nil || string(body) != "isi" {
		t.Fatal("file berubah", err)
	}
	request("GET", "/saya", budi, nil, 200)
	if _, err := store.DB.Exec("UPDATE sessions SET expires_at=unixepoch() WHERE account_id=(SELECT id FROM accounts WHERE username='budi')"); err != nil {
		t.Fatal(err)
	}
	request("GET", "/saya", budi, nil, 303)

	r := httptest.NewRequest("POST", origin+"/logout", nil)
	r.Header.Set("Origin", "https://lain.example")
	r.AddCookie(admin)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal("formulir berbeda asal diterima")
	}
	request("GET", "/admin/akun", admin, nil, 200)
}
