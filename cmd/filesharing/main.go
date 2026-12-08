package main

import (
	"context"
	"filesharing/internal/accounts"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"filesharing/internal/foundation"
	"filesharing/internal/web"
)

func main() {
	root := flag.String("root", defaultRoot(), "direktori instalasi dan penyimpanan")
	standalone := flag.Bool("mandiri", false, "mode mandiri: HTTPS sendiri di jaringan kantor tanpa Nginx (bawaan di Windows bila dijalankan tanpa opsi)")
	port := flag.Int("port", 8096, "port HTTPS mode mandiri")
	ip := flag.String("ip", "", "alamat IP server untuk mode mandiri (bawaan: dideteksi otomatis)")
	noBrowser := flag.Bool("tanpa-browser", false, "mode mandiri: jangan membuka browser")
	listen := flag.String("listen", "127.0.0.1:8096", "alamat HTTP lokal, atau unix:JALUR untuk soket Unix; diabaikan bila systemd menyerahkan soket")
	admin := flag.String("init-admin", "", "buat admin pertama dan tampilkan kata sandi acak sekali, lalu keluar")
	list := flag.Bool("list-accounts", false, "tampilkan daftar akun, lalu keluar")
	reset := flag.String("reset-password", "", "ganti kata sandi akun dengan kata sandi acak, cabut sesinya, lalu keluar")
	flag.Parse()
	if *list {
		if err := listAccounts(*root); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *reset != "" {
		if err := resetPassword(*root, *reset); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *admin != "" {
		if err := initAdmin(*root, *admin); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *standalone || (runtime.GOOS == "windows" && len(os.Args) == 1) {
		if err := runStandalone(*root, *ip, *port, !*noBrowser); err != nil {
			fmt.Fprintf(os.Stderr, "\nGAGAL: %v\n", err)
			waitBeforeExit()
			os.Exit(1)
		}
		return
	}
	if err := run(*root, *listen); err != nil {
		log.Fatal(err)
	}
}

// defaultRoot keeps data where a Windows PC keeps data for all users.
func defaultRoot() string {
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("ProgramData"); dir != "" {
			return filepath.Join(dir, "Berkas")
		}
	}
	return foundation.OfficeRoot
}

func run(root, listen string) error {
	store, err := foundation.Open(root)
	if err != nil {
		return err
	}
	defer store.DB.Close()
	lock, err := store.AcquireStorage()
	if err != nil {
		return err
	}
	defer lock.Close()
	listener, err := openListener(listen)
	if err != nil {
		return fmt.Errorf("membuka alamat HTTP: %w", err)
	}
	log.Printf("Berkas Kantor aktif di %s:%s", listener.Addr().Network(), listener.Addr())
	server := &http.Server{Handler: web.Handler(store), ReadHeaderTimeout: 5 * time.Second}
	return server.Serve(listener)
}

func initAdmin(root, username string) error {
	store, err := foundation.Open(root)
	if err != nil {
		return err
	}
	defer store.DB.Close()
	password, err := accounts.RandomSecret()
	if err != nil {
		return err
	}
	if err := accounts.Create(context.Background(), store.DB, username, username, password, true); err != nil {
		return err
	}
	_, err = fmt.Fprintf(os.Stdout, "Admin %s berhasil dibuat. Simpan kata sandi ini: %s\n", username, password)
	return err
}

// openListener prefers a socket passed by systemd socket activation, so the
// socket's owner and mode are set by the unit file and the application needs
// no membership in the web server's group.
func openListener(listen string) (net.Listener, error) {
	if pid, err := strconv.Atoi(os.Getenv("LISTEN_PID")); err == nil && pid == os.Getpid() {
		if n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS")); n != 1 {
			return nil, fmt.Errorf("systemd menyerahkan %d soket, diharapkan 1", n)
		}
		os.Unsetenv("LISTEN_PID")
		os.Unsetenv("LISTEN_FDS")
		os.Unsetenv("LISTEN_FDNAMES")
		file := os.NewFile(3, "systemd-socket")
		defer file.Close()
		return net.FileListener(file)
	}
	if path, ok := strings.CutPrefix(listen, "unix:"); ok {
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
			if conn, err := net.Dial("unix", path); err == nil {
				conn.Close()
				return nil, fmt.Errorf("soket %s sedang dipakai proses lain", path)
			}
			if err := os.Remove(path); err != nil {
				return nil, err
			}
		}
		return net.Listen("unix", path)
	}
	return net.Listen("tcp", listen)
}

func listAccounts(root string) error {
	store, err := foundation.Open(root)
	if err != nil {
		return err
	}
	defer store.DB.Close()
	list, err := accounts.List(context.Background(), store.DB)
	if err != nil {
		return err
	}
	fmt.Printf("%-24s %-10s %-9s %s\n", "NAMA PENGGUNA", "PERAN", "STATUS", "NAMA")
	for _, a := range list {
		status := "aktif"
		if !a.Active {
			status = "nonaktif"
		}
		fmt.Printf("%-24s %-10s %-9s %s\n", a.Username, a.Role, status, a.Name)
	}
	return nil
}

func resetPassword(root, username string) error {
	store, err := foundation.Open(root)
	if err != nil {
		return err
	}
	defer store.DB.Close()
	password, err := accounts.RandomSecret()
	if err != nil {
		return err
	}
	if err := accounts.ResetPassword(context.Background(), store.DB, username, password); err != nil {
		return err
	}
	_, err = fmt.Fprintf(os.Stdout, "Kata sandi %s diganti dan semua sesinya dicabut. Simpan kata sandi ini: %s\n", username, password)
	return err
}
