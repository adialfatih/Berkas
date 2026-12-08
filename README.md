# Berkas Kantor

Aplikasi berbagi file untuk jaringan kantor, berjalan di server milik sendiri, sehingga file kerja tidak perlu disimpan di Google Drive, Dropbox, atau WhatsApp. Satu executable Go dengan SQLite, tanpa layanan cloud dan tanpa aset dari internet. Antarmuka berbahasa Indonesia.

## Fitur

- **File Saya** bergaya file explorer: folder, unggah banyak file atau satu folder (seret-lepas), pindah dengan seret, ganti nama, hapus, dan pratinjau gambar.
- **Berbagi** ke akun tertentu atau ke **Publik Kantor**; izin folder berlaku untuk isinya. Tersedia halaman Detail akses, riwayat perubahan akses, dan tinjauan sebelum berbagi atau memindahkan.
- **Aktivitas file**: pemilik melihat berapa kali file dilihat dan diunduh, serta oleh siapa.
- **Kuota 10 GB per akun**, diperiksa di server, dengan rincian pemakaian per jenis file.
- **Akun**: admin membuat, menonaktifkan, dan mereset kata sandi pegawai. Pegawai wajib mengganti sandi awal; pengukur kekuatan sandi disediakan.
- **Pantau file (admin)**: resource server, pemakaian per akun, semua file beserta waktu terakhir dipakai, dan hapus massal file lama. Admin **tidak dapat membuka isi** file pribadi pegawai, dan pemilik diberi tahu bila filenya dihapus admin.
- Unggahan dialirkan ke disk (RAM rendah, diuji 1 GB) dan unggahan yang terputus bisa diulang.

## Cara termudah: PC Windows (mode mandiri)

1. Salin `Berkas.exe` ke PC yang akan menjadi server, lalu **klik dua kali**.
2. Bila Windows menanyakan pemasangan sertifikat, pilih **Yes**. Bila Windows Firewall menanyakan izin, pilih **Allow access**.
3. Browser terbuka di halaman penyiapan untuk membuat akun admin pertama. Jendela hitam Berkas menampilkan alamat untuk PC lain, misalnya `https://192.168.1.10:8096`.
4. Di setiap PC pegawai, buka alamat itu, klik **Pasang sertifikat** di halaman login, lalu jalankan file yang terunduh (cukup sekali per PC).

Biarkan jendela Berkas tetap terbuka selama dipakai. Data tersimpan di `C:\ProgramData\Berkas`. Agar alamatnya tidak berubah, atur IP tetap untuk PC server di router.

Dalam mode mandiri, Berkas membuat penerbit sertifikat (CA) sendiri. CA itu dibatasi (*name constraints*) hanya untuk alamat IP jaringan lokal, sehingga sertifikat yang dipasang di PC pegawai tidak dapat dipakai untuk menyamar sebagai situs internet. Mode ini juga bisa dijalankan di Linux dengan `filesharing -mandiri` (opsi: `-port`, `-ip`, `-root`, `-tanpa-browser`).

Build `Berkas.exe` dari Linux atau Windows:

```bash
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o Berkas.exe ./cmd/filesharing
```

## Server Linux dengan Nginx

### Kebutuhan

- PC server Linux dengan systemd dan Nginx (diuji di Ubuntu)
- Go 1.22 atau lebih baru (hanya untuk build)
- [mkcert](https://github.com/FiloSottile/mkcert) untuk sertifikat HTTPS di jaringan lokal
- Alamat IP server yang tetap (atur IP statis atau reservasi DHCP di router)

### Pemasangan

```bash
git clone https://github.com/adialfatih/Berkas.git && cd Berkas
go build -o deploy/build/filesharing ./cmd/filesharing

# Sertifikat untuk IP server (contoh 192.168.1.10)
IP=192.168.1.10
mkdir -p ~/.local/share/filesharing-certs
mkcert -cert-file ~/.local/share/filesharing-certs/$IP.pem -key-file ~/.local/share/filesharing-certs/$IP-key.pem $IP
cp "$(mkcert -CAROOT)/rootCA.pem" ~/.local/share/filesharing-certs/

sudo IP=$IP deploy/pasang.sh          # PORT=8096 dan ROOT=/data/project/filesharing bisa diubah
sudo -u filesharing /data/project/filesharing/bin/filesharing -root /data/project/filesharing -init-admin admin
```

Skrip pasang membuat akun sistem `filesharing`, direktori data bermode `0700`, unit systemd (aplikasi mendengar di soket Unix), dan situs Nginx HTTPS di `IP:PORT`. Firewall tidak diubah; contoh perintah `ufw` dicetak di akhir.

#### PC pegawai

Browser pegawai harus mempercayai sertifikat server. Buat pemasang Windows sekali, lalu bagikan ke setiap PC (klik dua kali, setujui izin administrator):

```bash
deploy/buat-bat-sertifikat.sh ~/.local/share/filesharing-certs/rootCA.pem $IP 8096
# hasil: deploy/windows/pasang-sertifikat.bat
```

> **Penting:** hanya `rootCA.pem` (sertifikat) yang dibagikan. **Jangan pernah** menyalin `rootCA-key.pem` dari folder `mkcert -CAROOT` ke PC lain.

## Perintah admin di server

```bash
B="sudo -u filesharing /data/project/filesharing/bin/filesharing -root /data/project/filesharing"
$B -list-accounts              # daftar akun
$B -reset-password NAMA        # kata sandi acak baru, semua sesi akun itu keluar
```

## Pengembangan

```bash
go run ./cmd/filesharing -root /tmp/berkas-uji -listen 127.0.0.1:8080
go run ./cmd/filesharing -root /tmp/berkas-uji -init-admin admin
go test -race ./...
```

## Keamanan

- Kata sandi disimpan dengan bcrypt dan sesi berlaku 12 jam. Server menyimpan hash token sesi, dan setiap permintaan memeriksa izin di server.
- CSP ketat (`default-src 'self'`), pemeriksaan Origin untuk POST, dan file disajikan hanya setelah pemeriksaan izin.
- Layanan dirancang untuk **jaringan lokal**. Jangan membukanya langsung ke internet.
- Belum ada pencadangan bawaan. Cadangkan folder `ROOT` (`data/` dan `storage/files/`) secara berkala.

Temukan celah keamanan? Laporkan secara pribadi lewat GitHub Security Advisories di repo ini, bukan lewat issue publik.

## Lisensi

MIT — lihat [LICENSE](LICENSE).
