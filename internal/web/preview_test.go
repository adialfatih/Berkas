package web

import (
	"fmt"
	"strings"
	"testing"
)

func TestImagePreviewFollowsAccess(t *testing.T) {
	o := newFileOffice(t)
	rina, budi, sari := o.employee("rina"), o.employee("budi"), o.employee("sari")
	png := "\x89PNG\r\n\x1a\nisi gambar"
	for i, name := range []string{"Foto.PNG", "catatan.txt", "logo.svg"} {
		body := png
		if w := o.upload(rina, name, i+1, len(body), strings.NewReader(body)); w.Code != 204 {
			t.Fatal(name, w.Code, w.Body)
		}
	}
	photo := fmt.Sprintf("/file/%d/lihat", o.id("Foto.PNG", "rina"))

	w := o.request(rina, "GET", photo, nil, nil)
	if w.Code != 200 || w.Body.String() != png {
		t.Fatalf("pemilik: %d %q", w.Code, w.Body)
	}
	h := w.Header()
	if h.Get("Content-Type") != "image/png" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("header pratinjau: %v", h)
	}
	// Hanya gambar raster; teks dan SVG tetap harus diunduh.
	for _, name := range []string{"catatan.txt", "logo.svg"} {
		o.page(rina, fmt.Sprintf("/file/%d/lihat", o.id(name, "rina")), nil, 415)
	}
	// Tanpa izin: tidak ada isi, sama seperti unduhan.
	o.page(budi, photo, nil, 404)
	o.page(nil, photo, nil, 303)

	o.share(rina, o.id("Foto.PNG", "rina"), o.accountID("budi"))
	if got := o.page(budi, photo, nil, 200); got != png {
		t.Fatalf("penerima: %q", got)
	}
	o.page(sari, photo, nil, 404)
	if page := o.page(budi, "/dibagikan", nil, 200); !strings.Contains(page, `data-preview="`+photo+`"`) {
		t.Fatal("daftar penerima tidak menautkan pratinjau")
	}
	if page := o.page(rina, "/saya", nil, 200); strings.Contains(page, fmt.Sprintf(`data-preview="/file/%d/lihat"`, o.id("logo.svg", "rina"))) {
		t.Fatal("SVG tidak boleh dipratinjau")
	}
}

func (o fileOffice) accountID(username string) int {
	o.t.Helper()
	return o.count("SELECT id FROM accounts WHERE username='" + username + "'")
}
