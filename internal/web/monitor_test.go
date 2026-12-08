package web

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"filesharing/internal/accounts"
)

func TestFileActivityAndAdminMonitoring(t *testing.T) {
	o := newFileOffice(t)
	rina, budi := o.employee("rina"), o.employee("budi")
	if err := accounts.Create(context.Background(), o.DB, "bos", "Bos", "sandi admin pertama", true); err != nil {
		t.Fatal(err)
	}
	admin := o.loginAs("bos", "sandi admin pertama", "/saya")
	for i, name := range []string{"Laporan.pdf", "Lama.zip", "foto.png"} {
		if w := o.upload(rina, name, i+1, 4, strings.NewReader("data")); w.Code != 204 {
			t.Fatal(name, w.Code)
		}
	}
	report := o.id("Laporan.pdf", "rina")
	o.share(rina, report, o.accountID("budi"))

	// Budi mengunduh dua kali dan membuka detail; unduhan lanjutan (Range) tidak dihitung lagi.
	file := fmt.Sprintf("/file/%d", report)
	for range 2 {
		if w := o.request(budi, "GET", file, nil, nil); w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	if w := o.request(budi, "GET", file, nil, map[string]string{"Range": "bytes=2-"}); w.Code != 206 {
		t.Fatal("range", w.Code)
	}
	o.page(budi, fmt.Sprintf("/item/%d/akses", report), nil, 200)
	// Pemilik membuka detail sendiri tidak menambah hitungan, tetapi unduhannya tercatat.
	o.page(rina, fmt.Sprintf("/item/%d/akses", report), nil, 200)
	o.request(rina, "GET", file, nil, nil)
	if n := o.count("SELECT count(*) FROM file_events"); n != 4 {
		t.Fatalf("jumlah aktivitas = %d", n)
	}
	detail := o.page(rina, fmt.Sprintf("/item/%d/akses", report), nil, 200)
	checkContains(t, detail, "Aktivitas file", "Dilihat</small><strong>1×", "Diunduh</small><strong>3×", "<strong>budi</strong>", "<strong>Anda</strong>")
	// Penerima tidak melihat aktivitas file orang lain.
	checkAbsent(t, o.page(budi, fmt.Sprintf("/item/%d/akses", report), nil, 200), "Aktivitas file")

	// Hanya admin yang bisa memantau; admin melihat nama tetapi tidak isi file pribadi.
	o.page(rina, "/admin/file", nil, 403)
	o.page(rina, "/admin/file/hapus?id=1", nil, 403)
	monitor := o.page(admin, "/admin/file", nil, 200)
	checkContains(t, monitor, "Laporan.pdf", "Lama.zip", "foto.png", "Disk data", "RAM server", "Pemakaian per akun")
	checkContains(t, o.page(admin, "/saya", nil, 200), "Pantau file", "File semua akun 12 B")
	checkAbsent(t, o.page(rina, "/saya", nil, 200), "Pantau file", "File semua akun")
	lama := o.id("Lama.zip", "rina")
	if w := o.request(admin, "GET", fmt.Sprintf("/file/%d", lama), nil, nil); w.Code == 200 {
		t.Fatal("admin dapat mengunduh file pribadi pegawai")
	}

	// Filter "tidak dipakai ≥ 90 hari" hanya menampilkan file yang lama tidak disentuh.
	old := time.Now().AddDate(0, 0, -200).Unix()
	if _, err := o.DB.Exec("UPDATE items SET created_at=?,updated_at=? WHERE id=?", old, old, lama); err != nil {
		t.Fatal(err)
	}
	if _, err := o.DB.Exec("UPDATE items SET updated_at=? WHERE id=?", old, lama); err != nil {
		t.Fatal(err)
	}
	idle := o.page(admin, "/admin/file?lama=90", nil, 200)
	checkContains(t, idle, "Lama.zip", "6 bulan lalu")
	checkAbsent(t, idle, "Laporan.pdf", "foto.png")
	checkContains(t, o.page(admin, "/admin/file?q=lap&urut=unduh", nil, 200), "Laporan.pdf")

	// Konfirmasi lalu hapus beberapa file; isi di disk ikut terhapus dan pemilik mendapat catatan.
	png := o.id("foto.png", "rina")
	confirm := o.page(admin, fmt.Sprintf("/admin/file/hapus?id=%d&id=%d&kembali=%s", lama, png, url.QueryEscape("/admin/file?lama=90")), nil, 200)
	checkContains(t, confirm, "Hapus 2 file?", "Lama.zip", "foto.png", `value="/admin/file?lama=90"`)
	checkContains(t, o.page(admin, "/admin/file/hapus?kembali=https://jahat.test/x", nil, 200), "Tidak ada file dipilih", `href="/admin/file"`)
	w := o.request(admin, "POST", "/admin/file/hapus", strings.NewReader(url.Values{"id": {fmt.Sprint(lama), fmt.Sprint(png)}, "kembali": {"/admin/file?lama=90"}}.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if w.Code != 303 || w.Header().Get("Location") != "/admin/file?bebas=8&dihapus=2&lama=90" {
		t.Fatalf("hapus admin: %d %s", w.Code, w.Header().Get("Location"))
	}
	if o.count("SELECT count(*) FROM items WHERE kind='file'") != 1 {
		t.Fatal("file tidak terhapus")
	}
	o.disk(o.FilesDir, 1)
	checkContains(t, o.page(admin, "/admin/file?bebas=8&dihapus=2&lama=90", nil, 200), "2 file dihapus, 8 B ruang dibebaskan")
	checkContains(t, o.page(rina, "/penyimpanan", nil, 200), "File Anda yang dihapus admin", "Lama.zip", "dihapus Bos")
	checkAbsent(t, o.page(budi, "/penyimpanan", nil, 200), "File Anda yang dihapus admin")
}
