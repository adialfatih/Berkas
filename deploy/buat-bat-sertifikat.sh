#!/bin/bash
# Membuat pemasang sertifikat Windows (klik dua kali) untuk PC pegawai.
#
#   deploy/buat-bat-sertifikat.sh [CA.pem] [IP] [PORT]
#
# CA.pem adalah sertifikat penerbit (bukan kuncinya), bawaan rootCA.pem dari
# mkcert. IP bawaan dideteksi dari rute utama PC ini; PORT bawaan 8096.
# Hasil: deploy/windows/pasang-sertifikat.bat (tidak ikut repo karena khusus
# untuk server Anda). Bagikan file itu ke PC pegawai.
set -euo pipefail

CA="${1:-$(mkcert -CAROOT 2>/dev/null)/rootCA.pem}"
IP="${2:-$(ip -4 route get 1.1.1.1 | grep -oP 'src \K[0-9.]+')}"
PORT="${3:-8096}"
OUT="$(cd "$(dirname "$0")" && pwd)/windows/pasang-sertifikat.bat"

[ -r "$CA" ] || { echo "GAGAL: sertifikat penerbit tidak ditemukan: $CA" >&2; exit 1; }
grep -q 'PRIVATE KEY' "$CA" && { echo "GAGAL: $CA berisi kunci privat; gunakan rootCA.pem" >&2; exit 1; }
openssl x509 -in "$CA" -noout >/dev/null || { echo "GAGAL: $CA bukan sertifikat" >&2; exit 1; }
URL="https://$IP:$PORT"
mkdir -p "$(dirname "$OUT")"

{
cat <<BAT
@echo off
setlocal
title Pasang sertifikat Berkas Kantor
rem Memasang penerbit sertifikat server Berkas Kantor ($URL)
rem ke daftar "Trusted Root Certification Authorities" komputer ini. Cukup sekali per PC.

net session >nul 2>&1
if errorlevel 1 (
    echo Meminta izin administrator...
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b
)

set "CERT=%TEMP%\\berkas-kantor-ca.crt"
(
BAT
openssl x509 -in "$CA" | sed 's/^/echo /'
cat <<BAT
) > "%CERT%"

certutil -addstore -f Root "%CERT%" >nul
if errorlevel 1 (
    del "%CERT%" >nul 2>&1
    echo.
    echo GAGAL memasang sertifikat. Hubungi admin aplikasi.
    pause
    exit /b 1
)
del "%CERT%" >nul 2>&1

echo.
echo Berhasil. PC ini sekarang mempercayai $URL
echo Bila browser sedang terbuka dan masih memberi peringatan, tutup lalu buka lagi.
echo.
start "" "$URL"
pause
BAT
} | sed 's/$/\r/' > "$OUT"
echo "Dibuat: $OUT"
openssl x509 -in "$CA" -noout -subject -enddate -fingerprint -sha1
