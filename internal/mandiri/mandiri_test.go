package mandiri

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAuthorityOnlyVouchesForPrivateAddresses(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(a.Cert)
	lan := net.ParseIP("192.168.1.10").To4()
	cert, err := a.ServerCertificate(dir, []net.IP{lan})
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool}); err != nil {
		t.Fatalf("sertifikat LAN ditolak: %v", err)
	}
	// Kunci penerbit yang dicuri tidak bisa dipakai menyamar sebagai situs publik.
	for _, forged := range []*x509.Certificate{
		{DNSNames: []string{"google.com"}},
		{IPAddresses: []net.IP{net.ParseIP("8.8.8.8")}},
	} {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		forged.SerialNumber, forged.Subject = serial(), pkix.Name{CommonName: "palsu"}
		forged.NotBefore, forged.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
		forged.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		der, err := x509.CreateCertificate(rand.Reader, forged, a.Cert, &key.PublicKey, a.key)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(der)
		if _, err := c.Verify(x509.VerifyOptions{Roots: pool}); err == nil {
			t.Fatalf("sertifikat palsu %v %v diterima", forged.DNSNames, forged.IPAddresses)
		}
	}

	// Membuka ulang memakai penerbit dan sertifikat yang sama; IP baru membuat sertifikat baru.
	again, err := LoadAuthority(dir)
	if err != nil || !bytes.Equal(again.PEM, a.PEM) {
		t.Fatalf("penerbit berubah: %v", err)
	}
	same, _ := again.ServerCertificate(dir, []net.IP{lan})
	if !bytes.Equal(same.Certificate[0], cert.Certificate[0]) {
		t.Fatal("sertifikat dibuat ulang tanpa perlu")
	}
	moved, _ := again.ServerCertificate(dir, []net.IP{net.ParseIP("10.0.0.7").To4()})
	if bytes.Equal(moved.Certificate[0], cert.Certificate[0]) {
		t.Fatal("IP baru tidak membuat sertifikat baru")
	}
}

func TestSplitServesHTTPSAndRedirectsHTTP(t *testing.T) {
	dir := t.TempDir()
	a, _ := LoadAuthority(dir)
	cert, _ := a.ServerCertificate(dir, []net.IP{net.IPv4(127, 0, 0, 1).To4()})
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	split := NewSplit(inner)
	defer split.Close()
	go (&http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "halo") })}).
		Serve(split.TLS(&tls.Config{Certificates: []tls.Certificate{*cert}}))
	go (&http.Server{Handler: http.HandlerFunc(RedirectHTTPS)}).Serve(split.Plain())

	addr := inner.Addr().String()
	pool := x509.NewCertPool()
	pool.AddCert(a.Cert)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "halo" {
		t.Fatalf("HTTPS: %q", body)
	}
	res, err = client.Get("http://" + addr + "/login?x=1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 301 || res.Header.Get("Location") != "https://"+addr+"/login?x=1" {
		t.Fatalf("HTTP: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	// Koneksi yang diam tidak menahan koneksi lain.
	idle, _ := net.Dial("tcp", addr)
	defer idle.Close()
	if res, err := client.Get("https://" + addr + "/"); err != nil {
		t.Fatal(err)
	} else {
		res.Body.Close()
	}
}

func TestInstallerBat(t *testing.T) {
	a, _ := LoadAuthority(t.TempDir())
	bat := string(InstallerBat(a.PEM, "https://192.168.1.10:8096"))
	for _, want := range []string{"echo -----BEGIN CERTIFICATE-----\r\n", "certutil -addstore -f Root", `start "" "https://192.168.1.10:8096"`, "'%~f0'", `"CERT=%TEMP%\berkas-kantor-ca.crt"`} {
		if !strings.Contains(bat, want) {
			t.Errorf("tidak memuat %q", want)
		}
	}
	if strings.Contains(strings.ReplaceAll(bat, "\r\n", ""), "\n") || strings.Contains(bat, "PRIVATE") {
		t.Fatal("baris tidak CRLF atau memuat kunci")
	}
}

func TestIsLocal(t *testing.T) {
	if !IsLocal("127.0.0.1:5000") || !IsLocal("[::1]:5000") || IsLocal("192.0.2.55:5000") || IsLocal("@") {
		t.Fatal("IsLocal salah")
	}
	for _, ip := range LocalIPs() {
		if !ip.IsPrivate() || !IsLocal(net.JoinHostPort(ip.String(), "1")) {
			t.Fatalf("alamat %v", ip)
		}
	}
}
