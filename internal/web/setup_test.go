package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"filesharing/internal/foundation"
)

func TestStandaloneSetupAndCertificate(t *testing.T) {
	store, err := foundation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	h := HandlerWith(store, Options{Authority: []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"), Address: "https://192.168.1.10:8096", Setup: true})
	do := func(remote, method, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://192.168.1.10:8096"+path, strings.NewReader(form.Encode()))
		r.RemoteAddr = remote
		r.Header.Set("Origin", "https://192.168.1.10:8096")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const here, other = "127.0.0.1:5000", "192.0.2.50:5000"

	// Sebelum ada admin, login mengarah ke penyiapan dan halaman depan menawarkan pembuatan admin.
	if w := do(other, "GET", "/login", nil); w.Code != 303 || w.Header().Get("Location") != "/siapkan" {
		t.Fatalf("login: %d %s", w.Code, w.Header().Get("Location"))
	}
	checkContains(t, do(other, "GET", "/", nil).Body.String(), "Buat admin pertama", "https://192.168.1.10:8096", `href="/sertifikat"`)

	// PC lain tidak boleh membuat admin pertama.
	form := url.Values{"name": {"Admin Kantor"}, "username": {"admin.kantor"}, "password": {"Kopi-Pagi-Hari-27"}, "confirm": {"Kopi-Pagi-Hari-27"}}
	if w := do(other, "GET", "/siapkan", nil); w.Code != 403 || !strings.Contains(w.Body.String(), "Hanya bisa dari PC server") {
		t.Fatalf("GET dari PC lain: %d", w.Code)
	}
	if w := do(other, "POST", "/siapkan", form); w.Code != 403 {
		t.Fatalf("POST dari PC lain: %d", w.Code)
	}
	checkContains(t, do(here, "GET", "/siapkan", nil).Body.String(), "Selamat datang", `data-username-from="#setup-username"`)

	// Sandi lemah dan konfirmasi berbeda ditolak dengan pesan.
	weak := url.Values{"name": {"A"}, "username": {"admin.kantor"}, "password": {"admin12345"}, "confirm": {"admin12345"}}
	if w := do(here, "POST", "/siapkan", weak); w.Code != 400 {
		t.Fatalf("sandi lemah: %d", w.Code)
	}
	mismatch := url.Values{"name": {"A"}, "username": {"admin.kantor"}, "password": {"Kopi-Pagi-Hari-27"}, "confirm": {"lain"}}
	checkContains(t, do(here, "POST", "/siapkan", mismatch).Body.String(), "Konfirmasi kata sandi belum sama", `value="admin.kantor"`)

	w := do(here, "POST", "/siapkan", form)
	if w.Code != 303 || w.Header().Get("Location") != "/admin/akun?baru=1" || len(w.Result().Cookies()) == 0 {
		t.Fatalf("penyiapan: %d %s", w.Code, w.Header().Get("Location"))
	}
	cookie := w.Result().Cookies()[0]
	r := httptest.NewRequest("GET", "https://192.168.1.10:8096/admin/akun?baru=1", nil)
	r.AddCookie(cookie)
	page := httptest.NewRecorder()
	h.ServeHTTP(page, r)
	checkContains(t, page.Body.String(), "Berkas Kantor siap dipakai", "unduh pemasang sertifikat")

	// Setelah admin ada, penyiapan tertutup dan login kembali normal.
	if w := do(here, "POST", "/siapkan", url.Values{"name": {"B"}, "username": {"kedua"}, "password": {"Teh-Sore-Hari-88"}, "confirm": {"Teh-Sore-Hari-88"}}); w.Code != 303 || w.Header().Get("Location") != "/login" {
		t.Fatalf("penyiapan kedua: %d %s", w.Code, w.Header().Get("Location"))
	}
	if n := countRows(t, store, "SELECT count(*) FROM accounts"); n != 1 {
		t.Fatalf("akun = %d", n)
	}
	checkContains(t, do(other, "GET", "/login", nil).Body.String(), "Pasang sertifikat")

	bat := do(other, "GET", "/sertifikat", nil)
	if bat.Code != 200 || !strings.Contains(bat.Header().Get("Content-Disposition"), ".bat") || !strings.Contains(bat.Body.String(), "echo AAAA\r\n") {
		t.Fatalf("unduhan .bat: %d %s", bat.Code, bat.Header())
	}
	if crt := do(other, "GET", "/sertifikat.crt", nil); crt.Code != 200 || !strings.HasPrefix(crt.Body.String(), "-----BEGIN CERTIFICATE") {
		t.Fatalf("unduhan .crt: %d", crt.Code)
	}
}

// The Nginx setup offers neither browser setup nor certificate downloads.
func TestOfficeModeHasNoSetup(t *testing.T) {
	store, err := foundation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	h := Handler(store)
	for path, want := range map[string]int{"/login": 200, "/sertifikat": 404, "/siapkan": 403} {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s = %d, ingin %d", path, w.Code, want)
		}
	}
	r := httptest.NewRequest("POST", "https://kantor.test/siapkan", strings.NewReader("name=A&username=a&password=Kopi-Pagi-Hari-27&confirm=Kopi-Pagi-Hari-27"))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Origin", "https://kantor.test")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || countRows(t, store, "SELECT count(*) FROM accounts") != 0 {
		t.Fatalf("penyiapan mode Nginx: %d", w.Code)
	}
}

func countRows(t *testing.T, s *foundation.Store, q string) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
