package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"filesharing/internal/foundation"
	"filesharing/internal/mandiri"
	"filesharing/internal/web"
)

// runStandalone serves Berkas over HTTPS on the office network by itself:
// it detects this PC's address, creates and trusts its own certificate,
// and opens the browser on the address the other PCs use.
func runStandalone(root, ipFlag string, port int, browser bool) error {
	fmt.Println("Menyiapkan Berkas Kantor...")
	store, err := foundation.Open(root)
	if err != nil {
		return fmt.Errorf("membuka data di %s: %w", root, err)
	}
	defer store.DB.Close()
	lock, err := store.AcquireStorage()
	if errors.Is(err, foundation.ErrStorageBusy) {
		return fmt.Errorf("Berkas Kantor sudah berjalan di PC ini. Cari jendela Berkas yang sudah terbuka, atau buka alamatnya di browser")
	}
	if err != nil {
		return fmt.Errorf("menyiapkan penyimpanan: %w", err)
	}
	defer lock.Close()

	ips := mandiri.LocalIPs()
	if ipFlag != "" {
		chosen := net.ParseIP(ipFlag).To4()
		if chosen == nil {
			return fmt.Errorf("alamat IP tidak valid: %s", ipFlag)
		}
		ips = append([]net.IP{chosen}, ips...)
	}
	offline := len(ips) == 0
	certIPs := append(append([]net.IP{}, ips...), net.IPv4(127, 0, 0, 1).To4())
	if offline {
		ips = []net.IP{certIPs[0]}
	}

	tlsDir := filepath.Join(root, "tls")
	_, statErr := os.Stat(filepath.Join(tlsDir, "ca.crt"))
	newAuthority := errors.Is(statErr, os.ErrNotExist)
	authority, err := mandiri.LoadAuthority(tlsDir)
	if err != nil {
		return err
	}
	cert, err := authority.ServerCertificate(tlsDir, certIPs)
	if err != nil {
		return fmt.Errorf("membuat sertifikat server: %w", err)
	}

	listener, port, err := listenFrom(port)
	if err != nil {
		return err
	}
	address := "https://" + ips[0].String() + ":" + strconv.Itoa(port)
	handler := web.HandlerWith(store, web.Options{Authority: authority.PEM, Address: address, Setup: true})

	split := mandiri.NewSplit(listener)
	httpsServer := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ErrorLog: log.New(quietTLS{}, "", 0)}
	redirect := &http.Server{Handler: http.HandlerFunc(mandiri.RedirectHTTPS), ReadHeaderTimeout: 5 * time.Second}
	go redirect.Serve(split.Plain())
	errs := make(chan error, 1)
	go func() {
		errs <- httpsServer.Serve(split.TLS(&tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12}))
	}()

	// The server PC trusts its own certificate, so its browser shows no warning.
	marker := filepath.Join(tlsDir, "dipercaya-"+safeName(os.Getenv("USERNAME")))
	if _, err := os.Stat(marker); runtime.GOOS == "windows" && (newAuthority || err != nil) {
		fmt.Println("\nWindows akan menanyakan pemasangan sertifikat Berkas Kantor. Pilih \"Yes\" / \"Ya\".")
		if err := mandiri.TrustOnThisPC(filepath.Join(tlsDir, "ca.crt")); err != nil {
			fmt.Printf("Sertifikat belum dipasang di PC ini (%v).\nBrowser akan memberi peringatan; Anda bisa memasangnya nanti lewat tombol \"Pasang sertifikat\".\n", err)
		} else {
			os.WriteFile(marker, nil, 0600)
		}
	}

	banner(address, ips, port, root, offline)
	page := address + "/"
	var hasAdmin bool
	store.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM accounts WHERE role='admin')").Scan(&hasAdmin)
	if !hasAdmin {
		page = address + "/siapkan"
	}
	if browser {
		if err := mandiri.OpenBrowser(page); err != nil {
			fmt.Printf("Buka %s di browser.\n", page)
		}
	}
	err = <-errs
	split.Close()
	redirect.Shutdown(context.Background())
	return err
}

// listenFrom listens on port, or on the next free port when it is taken.
func listenFrom(port int) (net.Listener, int, error) {
	var first error
	for p := port; p < port+10; p++ {
		l, err := net.Listen("tcp", ":"+strconv.Itoa(p))
		if err == nil {
			if p != port {
				fmt.Printf("Port %d sudah dipakai program lain; Berkas memakai port %d.\n", port, p)
			}
			return l, p, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, 0, fmt.Errorf("tidak ada port kosong mulai %d: %w", port, first)
}

func banner(address string, ips []net.IP, port int, root string, offline bool) {
	line := "================================================================"
	fmt.Println("\n" + line)
	fmt.Println("  Berkas Kantor AKTIF")
	fmt.Println()
	fmt.Printf("  Alamat untuk semua PC kantor:  %s\n", address)
	fmt.Printf("  IP server: %s    Port: %d\n", ips[0], port)
	for _, ip := range ips[1:] {
		fmt.Printf("  Alamat lain PC ini:            https://%s:%d\n", ip, port)
	}
	fmt.Printf("  Data tersimpan di:             %s\n", root)
	fmt.Println()
	if offline {
		fmt.Println("  PERHATIAN: PC ini belum terhubung ke jaringan kantor, sehingga")
		fmt.Println("  hanya bisa dibuka dari PC ini sendiri. Sambungkan kabel/Wi-Fi lalu")
		fmt.Println("  jalankan ulang Berkas.")
		fmt.Println()
	}
	fmt.Println("  * Biarkan jendela ini terbuka. Menutupnya menghentikan Berkas.")
	fmt.Println("  * Bila Windows Firewall menanyakan izin, pilih \"Allow access\"")
	fmt.Println("    (Izinkan) agar PC lain dapat terhubung.")
	fmt.Println("  * Agar alamat tidak berubah, minta IP tetap untuk PC ini di router.")
	fmt.Println(line)
	fmt.Println()
}

func safeName(s string) string {
	out := []rune{}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return "pengguna"
	}
	return string(out)
}

// waitBeforeExit keeps a double-clicked console window open so the user can
// read the error.
func waitBeforeExit() {
	if runtime.GOOS != "windows" {
		return
	}
	fmt.Println("\nTekan Enter untuk menutup jendela ini.")
	bufio.NewReader(os.Stdin).ReadString('\n')
}

// quietTLS drops the log lines browsers cause before they trust the
// certificate ("TLS handshake error ... unknown certificate").
type quietTLS struct{}

func (quietTLS) Write(p []byte) (int, error) {
	if !bytes.Contains(p, []byte("TLS handshake error")) {
		os.Stderr.Write(p)
	}
	return len(p), nil
}
