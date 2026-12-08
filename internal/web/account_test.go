package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"filesharing/internal/accounts"
)

func TestForcedPasswordChange(t *testing.T) {
	o := newFileOffice(t)
	ctx := context.Background()
	if err := accounts.Create(ctx, o.DB, "bos", "Bos", "sandi admin pertama", true); err != nil {
		t.Fatal(err)
	}
	admin := o.loginAs("bos", "sandi admin pertama", "/saya")

	// Admin membuat pegawai tanpa sandi: dipakai sandi awal.
	o.page(admin, "/admin/akun", url.Values{"name": {"Budi Santoso"}, "username": {"budi"}, "password": {""}}, 303)
	if list := o.page(admin, "/admin/akun", nil, 200); !strings.Contains(list, "Belum ganti sandi") {
		t.Fatal("status wajib ganti sandi tidak tampil")
	}
	budi := o.loginAs("budi", accounts.DefaultPassword, "/saya")
	// Semua halaman selain akun mengarah ke halaman ganti sandi.
	for _, path := range []string{"/saya", "/dibagikan", "/file/1", "/admin/akun"} {
		w := o.request(budi, "GET", path, nil, nil)
		if w.Code != 303 || w.Header().Get("Location") != "/akun" {
			t.Fatalf("GET %s saat wajib ganti sandi: %d %s", path, w.Code, w.Header().Get("Location"))
		}
	}
	if w := o.request(budi, "POST", "/akun/nama", strings.NewReader("name=X"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); w.Code != 303 || w.Header().Get("Location") != "/akun" {
		t.Fatalf("ganti nama saat wajib ganti sandi: %d", w.Code)
	}
	if w := o.upload(budi, "a.txt", 1, 1, strings.NewReader("a")); w.Code != 303 {
		t.Fatalf("unggah saat wajib ganti sandi: %d", w.Code)
	}
	if page := o.page(budi, "/akun", nil, 200); !strings.Contains(page, "Kata sandi sementara dari admin") || strings.Contains(page, `aria-label="Navigasi utama"`) {
		t.Fatal("halaman ganti sandi wajib tidak sesuai")
	}

	change := func(current, next, confirm string, status int, message string) {
		t.Helper()
		page := o.page(budi, "/akun/sandi", url.Values{"current": {current}, "password": {next}, "confirm": {confirm}}, status)
		if message != "" && !strings.Contains(page, message) {
			t.Fatalf("pesan %q tidak ada", message)
		}
	}
	change("keliru", "Kopi-Pagi-Hari-27", "Kopi-Pagi-Hari-27", 400, "Kata sandi saat ini salah")
	change(accounts.DefaultPassword, "Kopi-Pagi-Hari-27", "Kopi-Pagi-Hari-28", 400, "Konfirmasi")
	change(accounts.DefaultPassword, "pendek", "pendek", 400, "minimal 12")
	change(accounts.DefaultPassword, "budi-kopi-2026!", "budi-kopi-2026!", 400, "nama pengguna")
	change(accounts.DefaultPassword, "admin12345admin", "admin12345admin", 400, "sandi awal")
	change(accounts.DefaultPassword, "password123456", "password123456", 400, "mudah ditebak")

	other := o.loginAs("budi", accounts.DefaultPassword, "/saya")
	change(accounts.DefaultPassword, "Kopi-Pagi-Hari-27", "Kopi-Pagi-Hari-27", 303, "")
	o.page(budi, "/saya", nil, 200)
	o.page(other, "/saya", nil, 303) // sesi lain dikeluarkan
	o.loginFails("budi", accounts.DefaultPassword)

	// Admin mereset ke sandi awal: sesi keluar, wajib ganti lagi.
	budiID := o.accountID("budi")
	o.page(admin, "/admin/akun/"+itoa(budiID)+"/reset", url.Values{}, 303)
	if page := o.page(admin, "/admin/akun?reset="+itoa(budiID), nil, 200); !strings.Contains(page, "direset ke") {
		t.Fatal("pemberitahuan reset tidak tampil")
	}
	o.page(budi, "/saya", nil, 303)
	o.loginFails("budi", "Kopi-Pagi-Hari-27")
	budi = o.loginAs("budi", accounts.DefaultPassword, "/saya")
	w := o.request(budi, "GET", "/saya", nil, nil)
	if w.Header().Get("Location") != "/akun" {
		t.Fatal("setelah reset tidak wajib ganti sandi")
	}

	// Hanya admin yang bisa mereset, dan admin tidak bisa mereset admin.
	if err := accounts.Create(ctx, o.DB, "rina", "Rina", "kata sandi rina panjang", false); err != nil {
		t.Fatal(err)
	}
	rina := o.loginAs("rina", "kata sandi rina panjang", "/saya")
	o.page(rina, "/admin/akun/"+itoa(budiID)+"/reset", url.Values{}, 403)
	o.page(admin, "/admin/akun/"+itoa(o.accountID("bos"))+"/reset", url.Values{}, 404)
}

func TestAccountProfile(t *testing.T) {
	o := newFileOffice(t)
	ctx := context.Background()
	if err := accounts.Create(ctx, o.DB, "rina", "Rina", "kata sandi rina panjang", false); err != nil {
		t.Fatal(err)
	}
	if err := accounts.Create(ctx, o.DB, "budi", "Budi", "kata sandi budi panjang", false); err != nil {
		t.Fatal(err)
	}
	rina := o.loginAs("rina", "kata sandi rina panjang", "/saya")
	if page := o.page(rina, "/akun", nil, 200); !strings.Contains(page, `value="Rina"`) {
		t.Fatal("halaman akun")
	}
	o.page(rina, "/akun/nama", url.Values{"name": {"  "}}, 400)
	o.page(rina, "/akun/nama", url.Values{"name": {"Rina Wulandari"}}, 303)
	if page := o.page(rina, "/akun?ok=nama", nil, 200); !strings.Contains(page, "Rina Wulandari") || !strings.Contains(page, "Nama berhasil diganti") {
		t.Fatal("nama baru")
	}
	o.page(rina, "/akun/username", url.Values{"username": {"rina.w"}, "current": {"keliru"}}, 400)
	o.page(rina, "/akun/username", url.Values{"username": {"BUDI"}, "current": {"kata sandi rina panjang"}}, 400)
	o.page(rina, "/akun/username", url.Values{"username": {"rina w"}, "current": {"kata sandi rina panjang"}}, 400)
	o.page(rina, "/akun/username", url.Values{"username": {"rina.w"}, "current": {"kata sandi rina panjang"}}, 303)
	o.page(rina, "/saya", nil, 200) // sesi tetap berlaku
	o.loginFails("rina", "kata sandi rina panjang")
	o.loginAs("rina.w", "kata sandi rina panjang", "/saya")
}

func (o fileOffice) loginAs(username, password, want string) *http.Cookie {
	o.t.Helper()
	w := o.request(nil, "POST", "/login", strings.NewReader(url.Values{"username": {username}, "password": {password}}.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if w.Code != 303 || w.Header().Get("Location") != want {
		o.t.Fatalf("login %s: %d %s", username, w.Code, w.Header().Get("Location"))
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			return &http.Cookie{Name: cookieName, Value: c.Value}
		}
	}
	o.t.Fatal("cookie sesi tidak ada")
	return nil
}

func (o fileOffice) loginFails(username, password string) {
	o.t.Helper()
	w := o.request(nil, "POST", "/login", strings.NewReader(url.Values{"username": {username}, "password": {password}}.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if w.Code != 401 {
		o.t.Fatalf("login %s seharusnya gagal: %d", username, w.Code)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
