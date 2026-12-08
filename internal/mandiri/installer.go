package mandiri

import (
	"bytes"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// InstallerBat is a Windows script that trusts the authority on a PC: it asks
// for administrator rights, adds the certificate to the machine's root store,
// and opens address. Lines end in CRLF.
func InstallerBat(caPEM []byte, address string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, `@echo off
setlocal
title Pasang sertifikat Berkas Kantor
rem Memasang penerbit sertifikat server Berkas Kantor (%s)
rem ke daftar "Trusted Root Certification Authorities" komputer ini. Cukup sekali per PC.

net session >nul 2>&1
if errorlevel 1 (
    echo Meminta izin administrator...
    powershell -NoProfile -Command "Start-Process -FilePath '%%~f0' -Verb RunAs"
    exit /b
)

set "CERT=%%TEMP%%\berkas-kantor-ca.crt"
(
`, address)
	for _, line := range strings.Split(strings.TrimSpace(string(caPEM)), "\n") {
		fmt.Fprintf(&b, "echo %s\n", strings.TrimSpace(line))
	}
	fmt.Fprintf(&b, `) > "%%CERT%%"

certutil -addstore -f Root "%%CERT%%" >nul
if errorlevel 1 (
    del "%%CERT%%" >nul 2>&1
    echo.
    echo GAGAL memasang sertifikat. Hubungi admin aplikasi.
    pause
    exit /b 1
)
del "%%CERT%%" >nul 2>&1

echo.
echo Berhasil. PC ini sekarang mempercayai %s
echo Bila browser sedang terbuka dan masih memberi peringatan, tutup lalu buka lagi.
echo.
start "" "%s"
pause
`, address, address)
	return bytes.ReplaceAll(b.Bytes(), []byte("\n"), []byte("\r\n"))
}

// TrustOnThisPC adds the authority to the current Windows user's root store.
// Windows asks the user to confirm once; no administrator rights are needed.
func TrustOnThisPC(caPath string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	out, err := exec.Command("certutil", "-user", "-addstore", "Root", caPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}
