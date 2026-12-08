package web

import (
	"strings"
	"testing"
)

func TestStorageSummaryAndQuota(t *testing.T) {
	o := newFileOffice(t)
	rina := o.employee("rina")
	for i, f := range []struct{ name, body string }{
		{"Anggaran.xlsx", "1234567890"}, {"Rekap.XLSX", "12345"}, {"foto.jpg", "123"}, {"catatan", "1"},
	} {
		if w := o.upload(rina, f.name, i+1, len(f.body), strings.NewReader(f.body)); w.Code != 204 {
			t.Fatal(f.name, w.Code)
		}
	}
	page := o.page(rina, "/penyimpanan", nil, 200)
	checkContains(t, page, "Lembar kerja", "2 file", "15 B", "Gambar", "Lainnya", "19 B", "10,0 GB", "4 file dalam 0 folder")
	if strings.Index(page, "Lembar kerja") > strings.Index(page, "Gambar") {
		t.Fatal("jenis terbesar harus di atas")
	}
	// Meter sidebar ada di setiap halaman dan membuka rincian dalam modal.
	checkContains(t, o.page(rina, "/saya", nil, 200), `href="/penyimpanan" data-modal`, "19 B dari 10,0 GB terpakai", `data-quota-left="10737418221"`)

	o.Store.Quota = 20
	w := o.upload(rina, "besar.bin", 9, 2, strings.NewReader("12"))
	if w.Code != 413 || !strings.Contains(w.Body.String(), "Kuota penyimpanan") {
		t.Fatalf("melebihi kuota: %d %s", w.Code, w.Body)
	}
	if o.count("SELECT count(*) FROM items WHERE name='besar.bin'") != 0 {
		t.Fatal("file melebihi kuota tersimpan")
	}
}
