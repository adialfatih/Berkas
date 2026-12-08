package web

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func hidden(t *testing.T, html, name string) string {
	t.Helper()
	match := regexp.MustCompile(`name="` + name + `" value="([0-9a-f]+)"`).FindStringSubmatch(html)
	if len(match) != 2 {
		t.Fatalf("tidak ada %q di pratinjau", name)
	}
	return match[1]
}

func (o fileOffice) sharePreview(owner *http.Cookie, id int64, recipients ...int) (string, url.Values) {
	o.t.Helper()
	path := fmt.Sprintf("/item/%d/bagikan", id)
	form := url.Values{"baseline": {hidden(o.t, o.page(owner, path, nil, 200), "baseline")}}
	for _, r := range recipients {
		form.Add("recipient", strconv.Itoa(r))
	}
	p := o.page(owner, path, form, 200)
	form.Set("stamp", hidden(o.t, p, "stamp"))
	return p, form
}

func (o fileOffice) share(owner *http.Cookie, id int64, recipients ...int) {
	o.t.Helper()
	_, form := o.sharePreview(owner, id, recipients...)
	o.page(owner, fmt.Sprintf("/item/%d/bagikan", id), form, 303)
}

func checkContains(t *testing.T, body string, expected ...string) {
	t.Helper()
	for _, s := range expected {
		if !strings.Contains(body, s) {
			t.Fatalf("tampilan tidak memuat %q", s)
		}
	}
}
func checkAbsent(t *testing.T, body string, unexpected ...string) {
	t.Helper()
	for _, s := range unexpected {
		if strings.Contains(body, s) {
			t.Fatalf("tampilan memuat %q", s)
		}
	}
}

func TestSharingVisibilityAndRevocation(t *testing.T) {
	o := newFileOffice(t)
	rina, budi, sari, admin := o.employee("rina"), o.employee("budi"), o.employee("sari"), o.employee("admin")
	if _, err := o.DB.Exec("UPDATE accounts SET role='admin' WHERE username='admin'"); err != nil {
		t.Fatal(err)
	}
	bid := o.count("SELECT id FROM accounts WHERE username='budi'")
	sid := o.count("SELECT id FROM accounts WHERE username='sari'")
	upload := func(key int, path string) {
		t.Helper()
		if w := o.upload(rina, path, key, 3, strings.NewReader("isi")); w.Code != 204 {
			t.Fatal(w.Code, w.Body)
		}
	}
	upload(1, "Arsip privat/Dalam/Laporan Mei.txt")
	upload(2, "Arsip privat/khusus pemilik.txt")
	file := o.id("Laporan Mei.txt", "rina")
	root := o.id("Arsip privat", "rina")
	inner := o.id("Dalam", "rina")
	base := fmt.Sprintf("/item/%d", file)
	download := fmt.Sprintf("/file/%d", file)
	rootAccess := fmt.Sprintf("/item/%d/akses", root)
	preview, form := o.sharePreview(rina, file, bid, sid)
	checkContains(t, preview, "budi (budi)", "sari (sari)")
	o.page(budi, download, nil, 404)
	o.page(rina, base+"/bagikan", form, 303)
	for _, c := range []*http.Cookie{budi, sari} {
		checkContains(t, o.page(c, "/dibagikan", nil, 200), "Laporan Mei.txt", "rina")
		checkContains(t, o.page(c, base+"/akses", nil, 200), "rina", "budi (budi)", "sari (sari)", "Izin langsung")
		if got := o.page(c, download, nil, 200); got != "isi" {
			t.Fatal("isi unduhan")
		}
		checkAbsent(t, o.page(c, "/cari?q=privat", nil, 200), "Arsip privat")
		o.page(c, rootAccess, nil, 404)
		o.page(c, fmt.Sprintf("/saya?folder=%d", root), nil, 404)
	}
	for _, path := range []string{"/dibagikan", "/publik", "/cari?q=Laporan", "/saya"} {
		checkAbsent(t, o.page(admin, path, nil, 200), "Laporan Mei.txt")
	}
	o.page(admin, base+"/akses", nil, 404)
	o.page(admin, download, nil, 404)
	for _, c := range []*http.Cookie{budi, admin} {
		for _, path := range []string{"/atur", "/bagikan", "/hapus"} {
			o.page(c, base+path, nil, 404)
		}
		for _, action := range []string{"nama", "pindah", "bagikan", "hapus"} {
			o.page(c, base+"/"+action, url.Values{"name": {"baru"}, "folder": {"0"}, "stamp": {"0"}}, 404)
		}
	}
	if o.count("SELECT count(*) FROM access_history WHERE action='grant'") != 2 {
		t.Fatal("riwayat izin langsung")
	}
	preview, form = o.sharePreview(rina, root, bid)
	checkContains(t, preview, "2 file", "budi (budi)")
	upload(3, "Arsip privat/Dalam/Tambah.txt")
	o.page(rina, fmt.Sprintf("/item/%d/bagikan", root), form, 409)
	o.page(budi, rootAccess, nil, 404)
	o.share(rina, root, bid)
	upload(4, "Arsip privat/Dalam/Setelah.txt")
	checkContains(t, o.page(budi, rootAccess, nil, 200), "Dalam", "khusus pemilik.txt")
	checkContains(t, o.page(budi, fmt.Sprintf("/item/%d/akses", inner), nil, 200), "Setelah.txt")
	checkContains(t, o.page(budi, "/dibagikan?q=setelah", nil, 200), "Setelah.txt")
	checkContains(t, o.page(budi, base+"/akses", nil, 200), "Melalui folder Arsip privat", "Izin langsung")
	// Sari has access to the file but may not learn the name of Budi's source folder.
	checkAbsent(t, o.page(sari, base+"/akses", nil, 200), "Arsip privat")
	o.page(budi, "/folder", url.Values{"folder": {fmt.Sprint(root)}, "name": {"setor"}}, 404)
	w := o.request(budi, "POST", fmt.Sprintf("/unggah?folder=%d&path=setor.txt", root), strings.NewReader("x"), map[string]string{"X-Upload-ID": strings.Repeat("b", 32), "X-File-Size": "1"})
	if w.Code != 404 {
		t.Fatal("unggah ke folder bersama", w.Code)
	}
	o.share(rina, file, sid)
	o.page(budi, download, nil, 200)
	o.share(rina, root)
	o.page(budi, download, nil, 404)
	o.page(budi, rootAccess, nil, 404)
	checkAbsent(t, o.page(budi, "/cari?q=Laporan", nil, 200), "Laporan Mei.txt")
	o.page(sari, download, nil, 200)
	checkContains(t, o.page(rina, base+"/akses", nil, 200), "Mencabut akses dari budi")
	o.share(rina, root, 0)
	for _, c := range []*http.Cookie{rina, budi, sari, admin} {
		checkContains(t, o.page(c, "/publik?q=laporan", nil, 200), "Laporan Mei.txt")
		checkContains(t, o.page(c, base+"/akses", nil, 200), "Semua pegawai", "Melalui folder Arsip privat")
		o.page(c, download, nil, 200)
	}
	o.page(nil, download, nil, 303)
	o.page(nil, base+"/akses", nil, 303)
	o.page(nil, "/publik", nil, 303)
	if _, err := o.DB.Exec("UPDATE accounts SET active=0 WHERE username='admin'"); err != nil {
		t.Fatal(err)
	}
	o.page(admin, download, nil, 303)
	o.share(rina, root)
	checkAbsent(t, o.page(budi, "/publik", nil, 200), "Laporan Mei.txt")
	o.page(budi, download, nil, 404)
	o.page(sari, download, nil, 200)
}

func TestMoveAccessReview(t *testing.T) {
	o := newFileOffice(t)
	rina, budi, sari := o.employee("rina"), o.employee("budi"), o.employee("sari")
	bid := o.count("SELECT id FROM accounts WHERE username='budi'")
	sid := o.count("SELECT id FROM accounts WHERE username='sari'")
	for i, path := range []string{"Lama/Paket/a.txt", "Lama/Paket/Sub/b.txt", "Baru/c.txt"} {
		if w := o.upload(rina, path, i+1, 1, strings.NewReader("x")); w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	old, dest := o.id("Lama", "rina"), o.id("Baru", "rina")
	pkg, sub := o.id("Paket", "rina"), o.id("Sub", "rina")
	a, b := o.id("a.txt", "rina"), o.id("b.txt", "rina")
	o.share(rina, old, bid)
	o.share(rina, dest, sid)
	o.share(rina, sub, bid)
	move := fmt.Sprintf("/item/%d/pindah", pkg)
	form := url.Values{"folder": {fmt.Sprint(dest)}}
	p := o.page(rina, move, form, 200)
	checkContains(t, p, "budi (budi) · Kehilangan akses ke 2 item", "sari (sari) · Mendapat akses ke 4 item")
	o.page(sari, fmt.Sprintf("/file/%d", a), nil, 404)
	form.Set("stamp", hidden(t, p, "stamp"))
	o.share(rina, dest, 0)
	o.page(rina, move, form, 409)
	o.page(budi, fmt.Sprintf("/file/%d", a), nil, 200)
	form.Del("stamp")
	p = o.page(rina, move, form, 200)
	checkContains(t, p, "Semua pegawai", "4 item")
	form.Set("stamp", hidden(t, p, "stamp"))
	o.page(rina, move, form, 303)
	o.page(sari, fmt.Sprintf("/file/%d", a), nil, 200)
	checkContains(t, o.page(rina, fmt.Sprintf("/item/%d/akses", pkg), nil, 200), "Pindah ke Baru")
	o.share(rina, dest)
	o.page(budi, fmt.Sprintf("/file/%d", a), nil, 404)
	o.page(budi, fmt.Sprintf("/file/%d", b), nil, 200)
	o.page(sari, fmt.Sprintf("/file/%d", b), nil, 404)
}

func TestOverlappingDirectGrantsAndStaleEdit(t *testing.T) {
	o := newFileOffice(t)
	rina, budi := o.employee("rina"), o.employee("budi")
	bid := o.count("SELECT id FROM accounts WHERE username='budi'")
	if w := o.upload(rina, "memo.txt", 1, 1, strings.NewReader("x")); w.Code != 204 {
		t.Fatal(w.Code)
	}
	file := o.id("memo.txt", "rina")
	base := fmt.Sprintf("/item/%d", file)
	_, stale := o.sharePreview(rina, file)
	o.share(rina, file, 0, bid)
	o.page(rina, base+"/bagikan", stale, 409)
	checkContains(t, o.page(budi, base+"/akses", nil, 200), "Semua pegawai", "budi (budi)")
	o.share(rina, file, bid)
	checkAbsent(t, o.page(budi, "/publik", nil, 200), "memo.txt")
	checkContains(t, o.page(budi, "/dibagikan", nil, 200), "memo.txt")
	o.share(rina, file, bid)
	if n := o.count("SELECT count(*) FROM access_history"); n != 3 {
		t.Fatal("perubahan riwayat", n)
	}
	// A failure recording revocation must also roll back the permissions update.
	if _, err := o.DB.Exec("CREATE TRIGGER fail_history BEFORE INSERT ON access_history BEGIN SELECT RAISE(ABORT,'uji riwayat'); END;"); err != nil {
		t.Fatal(err)
	}
	_, revocation := o.sharePreview(rina, file)
	o.page(rina, base+"/bagikan", revocation, 500)
	o.page(budi, fmt.Sprintf("/file/%d", file), nil, 200)
	if n := o.count("SELECT count(*) FROM access_history"); n != 3 {
		t.Fatal("riwayat parsial", n)
	}
}
