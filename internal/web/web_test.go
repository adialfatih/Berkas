package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"filesharing/internal/foundation"
)

func TestOfflineHome(t *testing.T) {
	store, err := foundation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	handler := Handler(store)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	home := get("/")
	if home.Code != http.StatusOK || !strings.Contains(home.Body.String(), "Layanan tersedia") {
		t.Fatalf("halaman awal: %d %s", home.Code, home.Body)
	}
	for _, want := range []string{"Tentang Berkas Kantor", "Google Drive", "UU No. 27 Tahun 2022", "Peran kita bersama"} {
		if !strings.Contains(home.Body.String(), want) {
			t.Errorf("halaman awal tidak memuat %q", want)
		}
	}
	if login := get("/login"); !strings.Contains(login.Body.String(), `data-dialog="about-dialog"`) || !strings.Contains(login.Body.String(), "Kenapa file kerja") {
		t.Error("halaman login tidak punya tombol dan modal Tentang")
	}
	refs := regexp.MustCompile(`(?:href|src)="([^"]+)"`).FindAllStringSubmatch(home.Body.String(), -1)
	served := map[string]bool{}
	for _, match := range refs {
		ref := match[1]
		if strings.Contains(ref, "//") {
			t.Fatalf("referensi di luar aplikasi: %s", ref)
		}
		path, _, _ := strings.Cut(ref, "#")
		if !strings.HasPrefix(path, "/assets/") || served[path] {
			continue
		}
		served[path] = true
		if asset := get(path); asset.Code != http.StatusOK || asset.Body.Len() == 0 {
			t.Errorf("aset %s: %d", path, asset.Code)
		}
	}
	for _, want := range []string{"/assets/app.css", "/assets/app.js", "/assets/icons.svg", "/assets/favicon.svg"} {
		if !served[want] {
			t.Errorf("aset %s tidak dirujuk halaman awal", want)
		}
	}
	for _, path := range []string{"/data/filesharing.db", "/storage/files/uji", "/storage/tmp/uji"} {
		if w := get(path); w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d", path, w.Code)
		}
	}
}
