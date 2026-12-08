package web

import (
	"filesharing/internal/foundation"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// sectionOf names the sidebar entry highlighted for a page.
func sectionOf(view, scope string) string {
	switch view {
	case "personal.html", "manage.html", "remove.html", "move-review.html":
		return "saya"
	case "admin.html":
		return "admin"
	case "account.html":
		return "akun"
	case "storage.html":
		return "penyimpanan"
	case "admin-files.html", "admin-remove.html":
		return "pantau"
	case "library.html":
		if scope == "dibagikan" || scope == "publik" {
			return scope
		}
		return "cari"
	}
	return ""
}

type fileType struct{ Icon, Label string }

var fileTypes = map[string]fileType{}

func init() {
	for icon, group := range map[string]struct {
		label string
		exts  string
	}{
		"file-image":   {"Gambar", "jpg jpeg png gif bmp webp svg tif tiff heic"},
		"file-pdf":     {"Dokumen PDF", "pdf"},
		"file-doc":     {"Dokumen", "doc docx odt rtf txt md"},
		"file-sheet":   {"Lembar kerja", "xls xlsx ods csv"},
		"file-slides":  {"Presentasi", "ppt pptx odp"},
		"file-archive": {"Arsip", "zip rar 7z tar gz tgz bz2 xz"},
		"file-video":   {"Video", "mp4 mkv avi mov wmv webm"},
		"file-audio":   {"Audio", "mp3 wav ogg flac m4a aac"},
		"file-code":    {"Kode", "html css js json xml sql go py php java c cpp sh bat"},
	} {
		for _, ext := range strings.Fields(group.exts) {
			fileTypes[ext] = fileType{icon, group.label}
		}
	}
}

func typeOf(name, kind string) fileType {
	if kind == "folder" {
		return fileType{"folder", "Folder"}
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if t, ok := fileTypes[ext]; ok {
		return t
	}
	if ext != "" {
		return fileType{"file", "File " + strings.ToUpper(ext)}
	}
	return fileType{"file", "File"}
}

// humanSize formats bytes with Indonesian decimal commas.
func humanSize(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	value, unit := float64(n), ""
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		value /= 1024
		unit = u
		if value < 1024 {
			break
		}
	}
	precision := 1
	if value >= 100 {
		precision = 0
	}
	return strings.Replace(strconv.FormatFloat(value, 'f', precision, 64), ".", ",", 1) + " " + unit
}

var previewTypes = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
	"webp": "image/webp", "bmp": "image/bmp", "avif": "image/avif",
}

// previewType returns the Content-Type for an image shown inline, or "".
func previewType(name string) string {
	return previewTypes[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]
}

var viewFuncs = map[string]any{
	"previewable": func(name, kind string) bool { return kind == "file" && previewType(name) != "" },
	"fileIcon":    func(name, kind string) string { return typeOf(name, kind).Icon },
	"fileLabel":   func(name, kind string) string { return typeOf(name, kind).Label },
	"size":        humanSize,
	"quota":       func() int64 { return foundation.Quota },
	"left":        func(used int64) int64 { return max(foundation.Quota-used, 0) },
	"percent":     percent,
	"when":        when,
	"ago":         ago,
	"idleDays":    func(at int64) int { return int(time.Since(time.Unix(at, 0)).Hours() / 24) },
	"perMille":    func(v float64, cpus int) int { return percent(int64(v*1000), int64(cpus)*1000) },
	"load":        func(v float64) string { return strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1) },
	"selected":    func(a, b string) bool { return a == b },
}

// wib is the office time zone; it does not depend on the server's settings.
var wib = time.FixedZone("WIB", 7*3600)

var months = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

// when formats a Unix time as "8 Des 2026 14.03"; zero means never.
func when(at int64) string {
	if at <= 0 {
		return "—"
	}
	t := time.Unix(at, 0).In(wib)
	return fmt.Sprintf("%d %s %d %02d.%02d", t.Day(), months[t.Month()-1], t.Year(), t.Hour(), t.Minute())
}

// ago describes how long ago a Unix time was, in Indonesian.
func ago(at int64) string {
	if at <= 0 {
		return "belum pernah"
	}
	d := time.Since(time.Unix(at, 0))
	switch {
	case d < time.Minute:
		return "baru saja"
	case d < time.Hour:
		return fmt.Sprintf("%d menit lalu", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d jam lalu", int(d.Hours()))
	case d < 48*time.Hour:
		return "kemarin"
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d hari lalu", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%d bulan lalu", int(d.Hours()/24/30))
	default:
		return fmt.Sprintf("%d tahun lalu", int(d.Hours()/24/365))
	}
}

// percent is used/total as a whole percentage, at least 1 when anything is used.
func percent(used, total int64) int {
	if total <= 0 || used <= 0 {
		return 0
	}
	p := int(used * 100 / total)
	if p == 0 {
		p = 1
	}
	return min(p, 100)
}

type storageGroup struct {
	Icon, Label string
	Files       int
	Bytes       int64
}

type storageSummary struct {
	Used, Left     int64
	Files, Folders int
	Groups         []storageGroup
}

func summarize(files []foundation.StoredFile, folders int) storageSummary {
	sum := storageSummary{Files: len(files), Folders: folders}
	index := map[string]int{}
	for _, f := range files {
		t := typeOf(f.Name, "file")
		label := t.Label
		if t.Icon == "file" {
			label = "Lainnya"
		}
		i, ok := index[label]
		if !ok {
			i = len(sum.Groups)
			index[label] = i
			sum.Groups = append(sum.Groups, storageGroup{Icon: t.Icon, Label: label})
		}
		sum.Groups[i].Files++
		sum.Groups[i].Bytes += f.Size
		sum.Used += f.Size
	}
	sort.Slice(sum.Groups, func(a, b int) bool {
		if sum.Groups[a].Bytes != sum.Groups[b].Bytes {
			return sum.Groups[a].Bytes > sum.Groups[b].Bytes
		}
		return sum.Groups[a].Label < sum.Groups[b].Label
	})
	sum.Left = max(foundation.Quota-sum.Used, 0)
	return sum
}
