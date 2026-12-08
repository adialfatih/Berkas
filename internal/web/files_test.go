package web

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
)

type fileOffice struct {
	t *testing.T
	*foundation.Store
	http.Handler
}

func newFileOffice(t *testing.T) fileOffice {
	t.Helper()
	s, err := foundation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Close() })
	return fileOffice{t, s, Handler(s)}
}

func (o fileOffice) employee(name string) *http.Cookie {
	o.t.Helper()
	const password = "kata sandi pengujian"
	ctx := context.Background()
	if err := accounts.Create(ctx, o.DB, name, name, password, false); err != nil {
		o.t.Fatal(err)
	}
	token, err := accounts.Login(ctx, o.DB, name, password)
	if err != nil {
		o.t.Fatal(err)
	}
	return &http.Cookie{Name: cookieName, Value: token}
}

func (o fileOffice) request(cookie *http.Cookie, method, path string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	const origin = "https://kantor.test"
	r := httptest.NewRequest(method, origin+path, body)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	r.Header.Set("Origin", origin)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	o.ServeHTTP(w, r)
	return w
}

func (o fileOffice) page(cookie *http.Cookie, path string, form url.Values, status int) string {
	o.t.Helper()
	method := "GET"
	if form != nil {
		method = "POST"
	}
	w := o.request(cookie, method, path, strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if w.Code != status {
		o.t.Fatalf("%s %s: HTTP %d, ingin %d: %s", method, path, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}

func (o fileOffice) upload(cookie *http.Cookie, path string, key int, size int, body io.Reader) *httptest.ResponseRecorder {
	return o.request(cookie, "POST", "/unggah?path="+url.QueryEscape(path), body, map[string]string{
		"X-Upload-ID": fmt.Sprintf("%032x", key), "X-File-Size": strconv.Itoa(size),
	})
}

func (o fileOffice) id(name, owner string) int64 {
	o.t.Helper()
	var id int64
	if err := o.DB.QueryRow("SELECT i.id FROM items i JOIN accounts a ON a.id=i.owner_id WHERE i.name=? AND a.username=?", name, owner).Scan(&id); err != nil {
		o.t.Fatal(err)
	}
	return id
}

func (o fileOffice) count(sql string) int {
	o.t.Helper()
	var n int
	if err := o.DB.QueryRow(sql).Scan(&n); err != nil {
		o.t.Fatal(err)
	}
	return n
}

func (o fileOffice) disk(dir string, want int) {
	o.t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != want {
		o.t.Fatalf("%s: %d file, ingin %d, err=%v", dir, len(entries), want, err)
	}
}

func TestPersonalFiles(t *testing.T) {
	o := newFileOffice(t)
	rina, budi := o.employee("rina"), o.employee("budi")
	data := bytes.Repeat([]byte{0x00, 0x11, 0xff, '\n'}, 8193)
	path := "Arsip/Mei/catatan.txt"
	for _, test := range []struct {
		cookie *http.Cookie
		data   []byte
	}{{rina, data}, {budi, []byte("file Budi")}} {
		w := o.upload(test.cookie, path, 1, len(test.data), bytes.NewReader(test.data))
		if w.Code != 204 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := o.upload(rina, path, 1, len(data), bytes.NewReader(data)); w.Code != 204 {
		t.Fatal("retry", w.Code)
	}
	o.disk(o.FilesDir, 2)
	if o.count("SELECT count(*) FROM items") != 6 || o.count("SELECT count(*) FROM direct_permissions") != 0 {
		t.Fatal("struktur atau izin unggahan")
	}
	rinaFile := o.id("catatan.txt", "rina")
	rinaRoot := o.id("Arsip", "rina")
	rinaMay := o.id("Mei", "rina")
	rootURL := fmt.Sprintf("/saya?folder=%d", rinaRoot)
	fileURL := fmt.Sprintf("/file/%d", rinaFile)
	if got := o.page(rina, fileURL, nil, 200); !bytes.Equal([]byte(got), data) {
		t.Fatal("isi unduhan Rina")
	}
	if got := o.page(budi, fmt.Sprintf("/file/%d", o.id("catatan.txt", "budi")), nil, 200); got != "file Budi" {
		t.Fatal("isi unduhan Budi")
	}
	if got := o.page(rina, rootURL, nil, 200); !strings.Contains(got, "Mei") {
		t.Fatal("navigasi folder")
	}
	o.page(budi, rootURL, nil, 404)
	o.page(budi, fileURL, nil, 404)
	o.page(rina, "/folder", url.Values{"name": {"Baru"}}, 303)
	o.page(rina, "/folder", url.Values{"name": {"Arsip/Kosong/Dalam"}, "import": {"1"}}, 204)
	base := fmt.Sprintf("/item/%d", rinaFile)
	o.page(budi, base+"/nama", url.Values{"name": {"diubah"}}, 404)
	o.page(budi, base+"/pindah", url.Values{"folder": {"0"}}, 404)
	o.page(budi, base+"/hapus", url.Values{"stamp": {"apa"}}, 404)
	o.page(budi, "/folder", url.Values{"name": {"asing"}, "folder": {fmt.Sprint(rinaRoot)}}, 404)
	o.page(rina, base+"/pindah", url.Values{"folder": {fmt.Sprint(o.id("Arsip", "budi"))}}, 404)
	o.page(rina, fmt.Sprintf("/item/%d/pindah", rinaRoot), url.Values{"folder": {fmt.Sprint(rinaMay)}}, 409)
	if page := o.page(rina, base+"/atur", nil, 200); !strings.Contains(page, "Arsip / Kosong / Dalam") {
		t.Fatal("tujuan bertingkat tidak terlihat")
	}
	o.page(rina, base+"/nama", url.Values{"name": {"revisi.txt"}}, 303)
	o.page(rina, base+"/pindah", url.Values{"folder": {fmt.Sprint(o.id("Baru", "rina"))}}, 303)
	if o.count("SELECT count(*) FROM items WHERE name='revisi.txt' AND original_name='catatan.txt'") != 1 {
		t.Fatal("nama asli berubah")
	}
	deleteURL := fmt.Sprintf("/item/%d/hapus", rinaRoot)
	stampRE := regexp.MustCompile(`name="stamp" value="([0-9a-f]+)"`)
	preview := o.page(rina, deleteURL, nil, 200)
	if !strings.Contains(preview, "4 item") {
		t.Fatal("jumlah pratinjau", preview)
	}
	old := stampRE.FindStringSubmatch(preview)[1]
	o.page(rina, base+"/pindah", url.Values{"folder": {fmt.Sprint(rinaMay)}}, 303)
	o.page(rina, deleteURL, url.Values{"stamp": {old}}, 409)
	preview = o.page(rina, deleteURL, nil, 200)
	stamp := stampRE.FindStringSubmatch(preview)[1]
	// Fixture for a mixed-owner folder, including a foreign item several levels deep.
	res, err := o.DB.Exec("INSERT INTO items(owner_id,parent_id,kind,name) SELECT id,?,'folder','uji campuran' FROM accounts WHERE username='budi'", rinaMay)
	if err != nil {
		t.Fatal(err)
	}
	mixedID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	before := o.count("SELECT count(*) FROM items")
	if preview := o.page(rina, deleteURL, nil, 200); !strings.Contains(preview, "6 item") || strings.Contains(preview, "Hapus permanen") {
		t.Fatal("pratinjau campuran", preview)
	}
	o.page(rina, deleteURL, url.Values{"stamp": {stamp}}, 403)
	if o.count("SELECT count(*) FROM items") != before {
		t.Fatal("penghapusan parsial")
	}
	o.disk(o.FilesDir, 2)
	foreignURL := fmt.Sprintf("/item/%d/hapus", mixedID)
	foreignStamp := stampRE.FindStringSubmatch(o.page(budi, foreignURL, nil, 200))[1]
	o.page(budi, foreignURL, url.Values{"stamp": {foreignStamp}}, 303)
	preview = o.page(rina, deleteURL, nil, 200)
	o.page(rina, deleteURL, url.Values{"stamp": {stampRE.FindStringSubmatch(preview)[1]}}, 303)
	o.page(rina, fileURL, nil, 404)
	o.disk(o.FilesDir, 1)
	o.disk(o.TempDir, 0)
	if o.count("SELECT count(*) FROM removed_blobs") != 0 {
		t.Fatal("pembersihan blob belum tuntas")
	}
}

func TestInterruptedAndFullUpload(t *testing.T) {
	o := newFileOffice(t)
	rina := o.employee("rina")
	pipe, writer := io.Pipe()
	defer writer.Close()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- o.upload(rina, "Bulan/data.txt", 1, 100, pipe) }()
	if _, err := io.WriteString(writer, "potongan"); err != nil {
		t.Fatal(err)
	}
	o.disk(o.TempDir, 1)
	o.disk(o.FilesDir, 0)
	if o.count("SELECT count(*) FROM items") != 0 {
		t.Fatal("unggahan parsial terlihat")
	}
	o.page(rina, "/file/1", nil, 404)
	if err := writer.CloseWithError(io.ErrUnexpectedEOF); err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-done:
		if resp.Code != 400 {
			t.Fatal(resp.Code, resp.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("unggahan putus belum selesai")
	}
	o.disk(o.TempDir, 0)
	o.disk(o.FilesDir, 0)
	// Fill only the fixture's SQLite medium by capping it at its current page count.
	o.DB.SetMaxOpenConns(1)
	pages := o.count("PRAGMA page_count")
	if limit := o.count(fmt.Sprintf("PRAGMA max_page_count=%d", pages)); limit != pages {
		t.Fatal("kapasitas uji", limit)
	}
	longPath := strings.Repeat("laporan/", 300) + "data.txt"
	// Distinct nested directories consume multiple SQLite pages.
	resp := o.upload(rina, longPath, 1, 3, strings.NewReader("uji"))
	if resp.Code != 507 {
		t.Fatal("disk penuh", resp.Code, resp.Body)
	}
	o.disk(o.TempDir, 0)
	o.disk(o.FilesDir, 0)
	if o.count("SELECT count(*) FROM items") != 0 {
		t.Fatal("metadata parsial")
	}
	o.count("PRAGMA max_page_count=100000")
	resp = o.upload(rina, longPath, 1, 3, strings.NewReader("uji"))
	if resp.Code != 204 {
		t.Fatal("retry disk penuh", resp.Code, resp.Body)
	}
	resp = o.upload(rina, "Bulan/data.txt", 2, 3, strings.NewReader("uji"))
	if resp.Code != 204 {
		t.Fatal("retry koneksi", resp.Code, resp.Body)
	}
	o.disk(o.TempDir, 0)
	o.disk(o.FilesDir, 2)
}
