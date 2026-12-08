package web

import (
	"bufio"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
)

type serverStats struct {
	DiskUsed, DiskTotal, DiskFree int64
	MemUsed, MemTotal             int64
	Load1                         float64
	CPUs                          int
	AppMemory                     int64
	AllBytes                      int64
	Files                         int
}

type monitorPage struct {
	Stats    serverStats
	Accounts []foundation.AccountUse
	Files    []foundation.MonitoredFile
	Total    int
	Filter   foundation.FileFilter
	Owner    string
	Idle     string
	Removed  int
	Freed    int64
	Confirm  []foundation.RemovedFile
	Back     string
}

func diskUsage(path string) (used, total, free int64) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0, 0
	}
	total = int64(st.Blocks) * int64(st.Bsize)
	free = int64(st.Bavail) * int64(st.Bsize)
	used = total - int64(st.Bfree)*int64(st.Bsize)
	return used, total, free
}

func (s application) serverLoad(r *http.Request) (*accounts.ServerLoad, error) {
	used, total, _ := diskUsage(s.FilesDir)
	var all int64
	if err := s.DB.QueryRowContext(r.Context(), "SELECT coalesce(sum(size_bytes),0) FROM items WHERE kind='file'").Scan(&all); err != nil {
		return nil, err
	}
	return &accounts.ServerLoad{DiskUsed: used, DiskTotal: total, AllBytes: all}, nil
}

// memInfo reads total and available memory from /proc/meminfo, in bytes.
func memInfo() (used, total int64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	var available int64
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) < 2 {
			continue
		}
		kb, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			total = kb * 1024
		case "MemAvailable:":
			available = kb * 1024
		}
	}
	return total - available, total
}

func loadAverage() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func (s application) stats(r *http.Request) (serverStats, error) {
	var st serverStats
	st.DiskUsed, st.DiskTotal, st.DiskFree = diskUsage(s.FilesDir)
	st.MemUsed, st.MemTotal = memInfo()
	st.Load1, st.CPUs = loadAverage(), runtime.NumCPU()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	st.AppMemory = int64(m.Sys)
	err := s.DB.QueryRowContext(r.Context(), "SELECT count(*),coalesce(sum(size_bytes),0) FROM items WHERE kind='file'").Scan(&st.Files, &st.AllBytes)
	return st, err
}

func (s application) monitorFiles(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	q := r.URL.Query()
	var m monitorPage
	var err error
	m.Filter.Term = strings.TrimSpace(q.Get("q"))
	m.Filter.Owner, _ = strconv.ParseInt(q.Get("pemilik"), 10, 64)
	m.Filter.IdleDays, _ = strconv.Atoi(q.Get("lama"))
	m.Filter.Sort = q.Get("urut")
	m.Owner, m.Idle = q.Get("pemilik"), q.Get("lama")
	m.Removed, _ = strconv.Atoi(q.Get("dihapus"))
	m.Freed, _ = strconv.ParseInt(q.Get("bebas"), 10, 64)
	if m.Stats, err = s.stats(r); err != nil {
		serverError(w, err)
		return
	}
	if m.Accounts, err = s.AccountUsage(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	keep := url.Values{}
	for _, k := range []string{"q", "pemilik", "lama", "urut"} {
		if v := q.Get(k); v != "" {
			keep.Set(k, v)
		}
	}
	m.Back = "/admin/file"
	if len(keep) > 0 {
		m.Back += "?" + keep.Encode()
	}
	if m.Files, m.Total, err = s.MonitorFiles(r.Context(), m.Filter); err != nil {
		serverError(w, err)
		return
	}
	render(w, http.StatusOK, "admin-files.html", page{User: u, Section: "pantau", Monitor: m})
}

func adminIDs(values []string) []int64 {
	var ids []int64
	seen := map[int64]bool{}
	for _, v := range values {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) == 500 {
			break
		}
	}
	return ids
}

// safeBack keeps the return address on the monitoring page.
func safeBack(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "" || u.Scheme != "" || u.Path != "/admin/file" {
		return "/admin/file"
	}
	if q := u.Query().Encode(); q != "" {
		return u.Path + "?" + q
	}
	return u.Path
}

func (s application) confirmAdminRemoval(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	files, err := s.FilesByID(r.Context(), adminIDs(r.URL.Query()["id"]))
	if err != nil {
		serverError(w, err)
		return
	}
	back := safeBack(r.URL.Query().Get("kembali"))
	render(w, http.StatusOK, "admin-remove.html", page{User: u, Section: "pantau", Monitor: monitorPage{Confirm: files, Back: back}})
}

func (s application) adminRemoveFiles(w http.ResponseWriter, r *http.Request, u accounts.Account) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulir tidak valid.", http.StatusBadRequest)
		return
	}
	count, freed, err := s.AdminRemoveFiles(r.Context(), u.ID, adminIDs(r.PostForm["id"]))
	if err != nil {
		itemError(w, r, err)
		return
	}
	back, _ := url.Parse(safeBack(r.PostForm.Get("kembali")))
	q := back.Query()
	q.Del("dihapus")
	q.Del("bebas")
	q.Set("dihapus", strconv.Itoa(count))
	q.Set("bebas", strconv.FormatInt(freed, 10))
	back.RawQuery = q.Encode()
	http.Redirect(w, r, back.String(), http.StatusSeeOther)
}
