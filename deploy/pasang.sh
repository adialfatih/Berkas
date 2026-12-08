#!/bin/bash
# Pemasangan Berkas Kantor di PC server Linux (systemd + Nginx).
#
# Jalankan dari direktori sumber setelah build sebagai pengguna biasa:
#   go build -o deploy/build/filesharing ./cmd/filesharing
#   sudo deploy/pasang.sh
#
# Pengaturan lewat variabel lingkungan (semuanya opsional):
#   IP    alamat server di jaringan kantor (bawaan: alamat rute utama PC ini)
#   PORT  port HTTPS (bawaan 8096)
#   ROOT  lokasi program dan data (bawaan /data/project/filesharing)
#   CERT, KEY  sertifikat dan kuncinya untuk IP tersebut (bawaan: hasil mkcert
#         di ~/.local/share/filesharing-certs/IP.pem milik pengguna yang menjalankan sudo)
# Skrip tidak mengubah aturan firewall; contoh perintah ufw dicetak di akhir.
set -euo pipefail

SRC="$(cd "$(dirname "$0")/.." && pwd)"
IP="${IP:-$(ip -4 route get 1.1.1.1 | grep -oP 'src \K[0-9.]+')}"
PORT="${PORT:-8096}"
ROOT="${ROOT:-/data/project/filesharing}"
SVC_USER=filesharing
BIN="$SRC/deploy/build/filesharing"
OWNER_HOME="$(getent passwd "${SUDO_USER:-root}" | cut -d: -f6)"
CERTS="$OWNER_HOME/.local/share/filesharing-certs"
CERT="${CERT:-$CERTS/$IP.pem}"
KEY="${KEY:-$CERTS/$IP-key.pem}"

say() { printf '\n== %s\n' "$*"; }
die() { printf 'GAGAL: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "jalankan dengan sudo"
[ -x "$BIN" ] || die "executable belum dibuat: $BIN"
[[ "$IP" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "alamat IP tidak valid: $IP (atur dengan IP=...)"
[[ "$PORT" =~ ^[0-9]+$ ]] || die "port tidak valid: $PORT"
[ -r "$CERT" ] && [ -r "$KEY" ] || die "sertifikat tidak ditemukan: $CERT / $KEY"
echo "Alamat layanan: https://$IP:$PORT  ·  data: $ROOT"

say "Pemeriksaan awal"
if ss -ltnH "sport = :$PORT" | grep -q . && [ ! -e /etc/nginx/sites-enabled/filesharing ]; then
    ss -ltnpH "sport = :$PORT"
    die "port $PORT sudah dipakai proses lain"
fi
PARENT="$(dirname "$ROOT")"
mkdir -p "$PARENT"
df -h "$PARENT"

say "Akun layanan $SVC_USER"
if ! id "$SVC_USER" >/dev/null 2>&1; then
    useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$SVC_USER"
fi
# Akun layanan perlu izin melintas (x) pada setiap folder induk ROOT.
dir="$PARENT"
while [ "$dir" != / ]; do
    if ! sudo -u "$SVC_USER" test -x "$dir"; then
        setfacl -m "u:$SVC_USER:--x" "$dir"
    fi
    dir="$(dirname "$dir")"
done

say "Direktori $ROOT"
install -d -o "$SVC_USER" -g "$SVC_USER" -m 0700 "$ROOT"
install -d -o root -g "$SVC_USER" -m 0750 "$ROOT/bin"
for d in data storage storage/files storage/tmp; do
    install -d -o "$SVC_USER" -g "$SVC_USER" -m 0700 "$ROOT/$d"
done
was_active=0
systemctl is-active --quiet filesharing.service && was_active=1
[ "$was_active" -eq 1 ] && systemctl stop filesharing.service
install -o root -g "$SVC_USER" -m 0750 "$BIN" "$ROOT/bin/filesharing"

say "Sertifikat Nginx"
install -d -o root -g root -m 0755 /etc/nginx/filesharing
install -o root -g root -m 0644 "$CERT" /etc/nginx/filesharing/cert.pem
install -o root -g root -m 0600 "$KEY" /etc/nginx/filesharing/key.pem

say "Unit systemd"
install -o root -g root -m 0644 "$SRC/deploy/filesharing.socket" /etc/systemd/system/filesharing.socket
sed "s#/data/project/filesharing#$ROOT#g" "$SRC/deploy/filesharing.service" > /etc/systemd/system/filesharing.service
chmod 0644 /etc/systemd/system/filesharing.service
systemctl daemon-reload
systemctl enable --now filesharing.socket
systemctl enable filesharing.service
systemctl restart filesharing.service

say "Situs Nginx"
sed -e "s/__IP__/$IP/g" -e "s/__PORT__/$PORT/g" "$SRC/deploy/nginx-filesharing.conf" > /etc/nginx/sites-available/filesharing
chmod 0644 /etc/nginx/sites-available/filesharing
ln -sfn /etc/nginx/sites-available/filesharing /etc/nginx/sites-enabled/filesharing
if ! nginx -t; then
    rm -f /etc/nginx/sites-enabled/filesharing
    die "konfigurasi Nginx tidak valid; situs filesharing dinonaktifkan kembali"
fi
systemctl reload nginx

say "Pemeriksaan hasil"
sleep 1
systemctl --no-pager --lines=5 status filesharing.service || true
ss -ltnpH "sport = :$PORT"
CA="$(dirname "$CERT")/rootCA.pem"
[ -r "$CA" ] || CA=/etc/ssl/certs/ca-certificates.crt
code=$(curl -s -o /dev/null -w '%{http_code}' --cacert "$CA" "https://$IP:$PORT/" || true)
echo "HTTPS https://$IP:$PORT/ -> HTTP $code"
NET="$(ip -4 -o addr show | awk -v ip="$IP" '{split($4,a,"/"); if (a[1]==ip) print $4}')"

cat <<EOF

Selesai. Berkas Kantor aktif di:  https://$IP:$PORT

Langkah berikutnya:
  * Admin pertama (kata sandi hanya tampil sekali):
      sudo -u $SVC_USER $ROOT/bin/filesharing -root $ROOT -init-admin NAMA_ADMIN
  * Pemasang sertifikat untuk PC Windows pegawai:
      deploy/buat-bat-sertifikat.sh "$CA" $IP $PORT
  * Bila firewall (ufw) aktif, izinkan jaringan kantor, misalnya:
      sudo ufw allow proto tcp from ${NET:-JARINGAN/24} to $IP port $PORT
EOF
