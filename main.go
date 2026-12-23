// WaveFlow: a small local server for your PC. It serves WaveFlow app,
// keeps your data in planner-data.json next to this program, lets your phone
// sync over Wi-Fi, and sends reminder notifications.
package main

import (
	"crypto/tls"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type doc struct {
	V json.RawMessage `json:"v"`
	T int64           `json:"t"`
}

var (
	mu       sync.Mutex
	docs     = map[string]doc{}
	dataPath string
	port     int
	tlsPort  int
	exePath  string
)

// adoptData: a fresh install in a new folder starts from the newest data file
// of an older install next to it (for example ..\WaveFlow v8).
func adoptData() {
	if _, err := os.Stat(dataPath); err == nil {
		return
	}
	dir := filepath.Dir(dataPath)
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), "*", "planner-data.json"))
	best, bestT := "", time.Time{}
	for _, m := range matches {
		if filepath.Dir(m) == dir {
			continue
		}
		if fi, err := os.Stat(m); err == nil && fi.ModTime().After(bestT) {
			best, bestT = m, fi.ModTime()
		}
	}
	if best != "" {
		if b, err := os.ReadFile(best); err == nil && json.Valid(b) {
			os.WriteFile(dataPath, b, 0644)
		}
	}
}

func load() {
	adoptData()
	for _, p := range []string{dataPath, dataPath + ".bak"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var f struct {
			Docs map[string]doc `json:"docs"`
		}
		if json.Unmarshal(b, &f) == nil && f.Docs != nil {
			docs = f.Docs
			if p != dataPath {
				log.Println("data file was damaged; restored from the backup")
			}
			return
		}
	}
}

func persist() error {
	b, err := json.Marshal(map[string]any{"docs": docs})
	if err != nil {
		return err
	}
	tmp := dataPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	// Keep the previous good copy, then swap the new file in (rename replaces it in one step).
	if old, err := os.ReadFile(dataPath); err == nil && json.Valid(old) {
		_ = os.WriteFile(dataPath+".bak", old, 0644)
	}
	return os.Rename(tmp, dataPath)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func syncHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Docs map[string]doc `json:"docs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&in); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	mu.Lock()
	changed := false
	for id, d := range in.Docs {
		if len(id) > 120 || len(d.V) == 0 {
			continue
		}
		if cur, ok := docs[id]; !ok || d.T > cur.T {
			docs[id] = d
			changed = true
		}
	}
	if changed {
		if err := persist(); err != nil {
			log.Println("save failed:", err)
		}
	}
	out, _ := json.Marshal(map[string]any{"docs": docs})
	mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(out)
}

func lanIPs() []string {
	var ips []string
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				ips = append(ips, n.IP.String())
			}
		}
	}
	return ips
}

// ---------- reminders ----------

type remSettings struct {
	Rem struct {
		Count   int    `json:"count"`
		Every   int    `json:"every"`
		AllDay  bool   `json:"allday"`
		From    string `json:"from"`
		To      string `json:"to"`
		Ntfy    string `json:"ntfy"`
		Morning string `json:"morning"`
	} `json:"rem"`
}

type status struct {
	Date  string `json:"date"`
	Chans []struct {
		Name string `json:"name"`
		Left map[string]struct {
			N   int    `json:"n"`
			Per string `json:"per"`
		} `json:"left"`
		Behind map[string]int `json:"behind"`
	} `json:"chans"`
	Types map[string]struct {
		One  string `json:"one"`
		Many string `json:"many"`
	} `json:"types"`
	Posts []struct {
		At int64  `json:"at"`
		L  string `json:"l"`
	} `json:"posts"`
	CI []string `json:"ci"`
}

// typeKeys lists Shorts, videos and any content types the person added themselves.
func (st status) typeKeys() []string {
	ks := []string{"shorts", "videos"}
	var extra []string
	for k := range st.Types {
		if k != "shorts" && k != "videos" {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	return append(ks, extra...)
}

func (st status) count(t string, n int) string {
	switch t {
	case "shorts":
		return plural(n, "Short", "Shorts")
	case "videos":
		return plural(n, "video", "videos")
	}
	if x, ok := st.Types[t]; ok && x.Many != "" {
		return plural(n, x.One, x.Many)
	}
	return plural(n, "upload", "uploads")
}


func readSettings() (remSettings, status) {
	mu.Lock()
	defer mu.Unlock()
	var s remSettings
	var st status
	if d, ok := docs["settings"]; ok {
		json.Unmarshal(d.V, &s)
	}
	if d, ok := docs["status"]; ok {
		json.Unmarshal(d.V, &st)
	}
	return s, st
}

func hm(s string) int {
	var h, m int
	fmt.Sscanf(s, "%d:%d", &h, &m)
	return h*60 + m
}

// reminderSlots gives the minutes of the day to remind at: every N minutes
// (around the clock or inside a window), or N reminders spread over a window.
func reminderSlots(s remSettings) []int {
	r := s.Rem
	if r.Every > 0 {
		every := r.Every
		if every < 30 {
			every = 30
		}
		a, b := 0, 1439
		if !r.AllDay {
			a, b = hm(r.From), hm(r.To)
			if b < a {
				b = a
			}
		}
		var out []int
		for x := a; x <= b && len(out) < 48; x += every {
			out = append(out, x)
		}
		return out
	}
	return reminderTimes(r.Count, r.From, r.To)
}

func reminderTimes(count int, from, to string) []int {
	if count <= 0 {
		return nil
	}
	if count > 12 {
		count = 12
	}
	a, b := hm(from), hm(to)
	if b < a {
		b = a
	}
	out := make([]int, count)
	for i := range out {
		if count == 1 {
			out[i] = a
		} else {
			out[i] = a + int(float64(i)*float64(b-a)/float64(count-1)+0.5)
		}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// message describes what's left today, or "" if everything is done.
func reminderMessage(st status, today string) string {
	if st.Date != today {
		return "You haven't ticked anything off today. Open WaveFlow and get the first one done."
	}
	var parts []string
	for _, c := range st.Chans {
		var bits []string
		for _, t := range st.typeKeys() {
			l, ok := c.Left[t]
			if !ok || l.N <= 0 {
				continue
			}
			s := st.count(t, l.N)
			if l.Per == "week" {
				s += " this week"
			} else if l.Per == "month" {
				s += " this month"
			}
			bits = append(bits, s)
		}
		if len(bits) > 0 {
			parts = append(parts, c.Name+": "+strings.Join(bits, ", "))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Still to upload. " + strings.Join(parts, ". ") + "."
}

func notify(title, msg, _ string) {
	go desktopNotify(title, msg)
}

// morningMessage says how far behind the person is, once the day has rolled over.
func morningMessage(st status, today, yesterday string) string {
	var parts []string
	for _, c := range st.Chans {
		var bits []string
		for _, t := range st.typeKeys() {
			n := 0
			if st.Date == today {
				n = c.Behind[t]
			} else if st.Date == yesterday {
				if l, ok := c.Left[t]; ok && l.Per == "day" {
					n = l.N
				}
			}
			if n <= 0 {
				continue
			}
			bits = append(bits, st.count(t, n))
		}
		if len(bits) > 0 {
			parts = append(parts, strings.Join(bits, " and ")+" behind on "+c.Name)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "You're " + strings.Join(parts, ", ") + ". They're in your backlog for today."
}

var safeName = regexp.MustCompile(`[^\w.-]`)

func backupDir() string { return filepath.Join(filepath.Dir(exePath), "Backups") }

// autoBackupLoop keeps one backup a day in Backups\, the newest 14.
func autoBackupLoop() {
	time.Sleep(30 * time.Second)
	for {
		dir := backupDir()
		name := filepath.Join(dir, "auto-"+time.Now().Format("2006-01-02")+".json")
		if _, err := os.Stat(name); err != nil {
			mu.Lock()
			vals := map[string]json.RawMessage{}
			for id, d := range docs {
				vals[id] = d.V
			}
			b, err := json.Marshal(map[string]any{"app": "WaveFlow", "v": version, "at": time.Now().UnixMilli(), "docs": vals})
			mu.Unlock()
			if err == nil && len(vals) > 0 {
				os.MkdirAll(dir, 0755)
				os.WriteFile(name, b, 0644)
				ents, _ := filepath.Glob(filepath.Join(dir, "auto-*.json"))
				sort.Strings(ents)
				for len(ents) > 14 {
					os.Remove(ents[0])
					ents = ents[1:]
				}
			}
		}
		time.Sleep(time.Hour)
	}
}

func morningFile() string { return filepath.Join(filepath.Dir(exePath), "planner-morning.txt") }

func reminderLoop() {
	sent := map[string]bool{}
	for {
		now := time.Now()
		today := now.Format("2006-01-02")
		mins := now.Hour()*60 + now.Minute()
		s, st := readSettings()
		mt := s.Rem.Morning
		if mt == "" {
			mt = "09:00"
		}
		if mins >= hm(mt) {
			if b, _ := os.ReadFile(morningFile()); strings.TrimSpace(string(b)) != today {
				os.WriteFile(morningFile(), []byte(today), 0644)
				yest := now.AddDate(0, 0, -1).Format("2006-01-02")
				if msg := morningMessage(st, today, yest); msg != "" {
					notify("You're behind", msg, s.Rem.Ntfy)
				}
			}
		}
		for i, t := range reminderSlots(s) {
			k := fmt.Sprintf("%s-%d-%d", today, i, t)
			// fire at the slot, or up to 10 minutes late (e.g. PC just woke)
			if mins >= t && mins < t+10 && !sent[k] {
				sent[k] = true
				if msg := reminderMessage(st, today); msg != "" {
					notify("Upload reminder", msg, s.Rem.Ntfy)
				}
			}
		}
		for _, t := range st.CI {
			k := "ci-" + today + "-" + t
			if mins >= hm(t) && mins < hm(t)+10 && !sent[k] {
				sent[k] = true
				if reminderMessage(st, today) != "" {
					notify("Quick check-in", "What are you doing right now? Answer two quick questions in WaveFlow and it'll find you a time to make videos.", s.Rem.Ntfy)
				}
			}
		}
		for _, p := range st.Posts {
			for _, lead := range []int64{10, 0} {
				at := p.At - lead*60000
				k := fmt.Sprintf("post-%d-%d", p.At, lead)
				if n := now.UnixMilli(); n >= at && n < at+10*60000 && !sent[k] {
					sent[k] = true
					if lead > 0 {
						notify("Posting in 10 minutes", p.L, s.Rem.Ntfy)
					} else {
						notify("Time to post", p.L, s.Rem.Ntfy)
					}
				}
			}
		}
		if len(sent) > 200 {
			sent = map[string]bool{}
		}
		time.Sleep(20 * time.Second)
	}
}

func main() {
	flag.IntVar(&port, "port", 8788, "port for this PC's app window (loopback only)")
	flag.IntVar(&tlsPort, "tls-port", 8789, "encrypted port for phones")
	noOpen := flag.Bool("no-browser", false, "don't open the browser on start")
	prep := flag.String("prep", "", "used by the installer: get this folder ready for a new version")
	closeIt := flag.Bool("close", false, "close the running copy")
	flag.Parse()

	exePath, _ = os.Executable()
	dataPath = filepath.Join(filepath.Dir(exePath), "planner-data.json")
	local := fmt.Sprintf("http://localhost:%d", port)

	if *closeIt {
		http.Post(local+"/api/quit", "text/plain", nil)
		time.Sleep(1500 * time.Millisecond)
		return
	}
	if *prep != "" {
		prepInstall(*prep, local)
		return
	}

	// Already running? A newer build takes over from an older one; otherwise just show the window.
	if running, newer := probe(local); running {
		if newer || !takeOver(local) {
			if !*noOpen {
				showRunning(local)
			}
			return
		}
	}
	ln, err := listenRetry(fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		if !*noOpen {
			showRunning(local)
		}
		return
	}
	if err := setupSecurity(); err != nil {
		log.Fatal("couldn't set up encryption: ", err)
	}
	tln, err := listenRetry(fmt.Sprintf("0.0.0.0:%d", tlsPort))
	if err != nil {
		log.Println("phone sync port busy:", err)
	}
	load()
	if len(inherited) > 0 {
		mu.Lock()
		if docs == nil {
			docs = map[string]doc{}
		}
		for id, d := range inherited {
			if cur, ok := docs[id]; !ok || d.T > cur.T {
				docs[id] = d
			}
		}
		persist()
		mu.Unlock()
	}

	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	mux := http.NewServeMux()
	mux.HandleFunc("/api/sync", syncHandler)
	googleRoutes(mux)
	inspoRoutes(mux)
	updateRoutes(mux)
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{"version": version}) })
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		go func() { time.Sleep(200 * time.Millisecond); os.Exit(0) }()
	})
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"ips": lanIPs(), "ts": tailscaleIPs(), "port": tlsPort, "autostart": autostartOn(), "autostartSupported": autostartSupported(), "shortcuts": shortcutsOn(), "phoneSeen": phoneSeen.Load()}
		if isLocal(r) && r.TLS == nil {
			out["pair"] = pairCode()
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		if err := makeShortcuts(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"ok": shortcutsOn()})
	})
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		requestShow()
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/pair/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		if err := resetPairing(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"pair": pairCode()})
	})
	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		var in struct{ URL string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		u, err := url.Parse(strings.TrimSpace(in.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			http.Error(w, "not a web link", 400)
			return
		}
		openURL(u.String())
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/openpath", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		var in struct{ Path string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		p := filepath.Clean(strings.Trim(strings.TrimSpace(in.Path), `"`))
		if _, err := os.Stat(p); err != nil || !filepath.IsAbs(p) {
			http.Error(w, "That folder or file isn't on this PC.", 404)
			return
		}
		openPath(p)
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/pair", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"proof": pairProof(), "version": version})
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		st, set := docs["status"].V, docs["settings"].V
		mu.Unlock()
		var s struct {
			Rem json.RawMessage `json:"rem"`
		}
		json.Unmarshal(set, &s)
		writeJSON(w, map[string]any{"status": json.RawMessage(orNull(st)), "rem": json.RawMessage(orNull(s.Rem))})
	})
	mux.HandleFunc("/api/autostart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		var in struct{ On bool }
		json.NewDecoder(r.Body).Decode(&in)
		if err := setAutostart(in.On); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"on": autostartOn()})
	})
	mux.HandleFunc("/api/dev", func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		s, st := readSettings()
		today := time.Now().Format("2006-01-02")
		switch r.URL.Query().Get("do") {
		case "rem":
			msg := reminderMessage(st, today)
			if msg == "" {
				msg = "Nothing is left today, so a real reminder would stay quiet."
			}
			notify("Upload reminder", msg, "")
		case "ci":
			notify("Quick check-in", "What are you doing right now? Answer two quick questions in WaveFlow and it'll find you a time to make videos.", "")
		case "morning":
			os.Remove(morningFile())
		}
		now := time.Now()
		mins := now.Hour()*60 + now.Minute()
		next := -1
		for _, t := range reminderSlots(s) {
			if t > mins {
				next = t
				break
			}
		}
		writeJSON(w, map[string]any{"version": version, "dir": filepath.Dir(exePath), "date": st.Date, "slots": reminderSlots(s), "next": next, "ci": st.CI, "posts": len(st.Posts)})
	})
	mux.HandleFunc("/api/notify-test", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		s, st := readSettings()
		msg := reminderMessage(st, time.Now().Format("2006-01-02"))
		if msg == "" {
			msg = "Everything for today is done. Reminders are working."
		}
		notify("Upload reminder (test)", msg, s.Rem.Ntfy)
		writeJSON(w, map[string]any{"ok": true})
	})
	// Backups and exports, written next to the app (only from this PC's own window).
	mux.HandleFunc("/api/save", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		name := safeName.ReplaceAllString(r.URL.Query().Get("name"), "_")
		if name == "" || strings.HasPrefix(name, ".") {
			http.Error(w, "bad name", 400)
			return
		}
		dir := backupDir()
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			dir = filepath.Join(filepath.Dir(exePath), "Exports")
		}
		os.MkdirAll(dir, 0755)
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err != nil {
			http.Error(w, "read failed", 400)
			return
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0644); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"path": path})
	})
	mux.HandleFunc("/api/openfolder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		dir := backupDir()
		if r.URL.Query().Get("which") == "exports" {
			dir = filepath.Join(filepath.Dir(exePath), "Exports")
		}
		os.MkdirAll(dir, 0755)
		openURL(dir)
		writeJSON(w, map[string]any{"ok": true, "path": dir})
	})
	mux.HandleFunc("/api/overlay/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		overlayResetPos()
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/backupfile", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if !isLocal(r) || r.TLS != nil || name == "" || safeName.MatchString(name) || strings.HasPrefix(name, ".") {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, filepath.Join(backupDir(), name))
	})
	mux.HandleFunc("/api/backups", func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		ents, _ := os.ReadDir(backupDir())
		var out []map[string]any
		for _, e := range ents {
			if i, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".json") {
				out = append(out, map[string]any{"name": e.Name(), "size": i.Size(), "at": i.ModTime().UnixMilli()})
			}
		}
		writeJSON(w, map[string]any{"dir": backupDir(), "list": out})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})

	go reminderLoop()
	go autoBackupLoop()
	go overlayLoop()
	if autostartOn() {
		setAutostart(true) // point "Start with Windows" at this copy of the app
	}
	h := requireAuth(mux)
	fmt.Println("WaveFlow is running at " + local)
	for _, ip := range append(lanIPs(), tailscaleIPs()...) {
		fmt.Printf("Phone: https://%s:%d  pairing code %s\n", ip, tlsPort, pairCode())
	}
	if tln != nil {
		ts := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second,
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{tlsCert}, MinVersion: tls.VersionTLS12}}
		go func() { log.Println(ts.ServeTLS(tln, "", "")) }()
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() { log.Fatal(srv.Serve(ln)) }()
	windowLoop(local, !*noOpen) // runs the app window on this (main) thread; never returns
}

// showRunning brings up the window of the copy that's already running.
func showRunning(local string) {
	c := &http.Client{Timeout: 3 * time.Second}
	if r, err := c.Post(local+"/api/show", "text/plain", nil); err == nil {
		r.Body.Close()
		if r.StatusCode == 200 {
			return
		}
	}
	openBrowser(local)
}

const version = 24

// takeOver asks an older copy that's already running to quit, so a newer
// build can replace it. Returns true if the old copy was asked to stop.
var inherited map[string]doc

func orNull(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}

// probe reports whether a planner already runs here, and whether it is this version or newer.
func probe(local string) (running, newer bool) {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(local + "/api/version")
	if err != nil {
		return false, false
	}
	defer resp.Body.Close()
	var v struct{ Version int }
	json.NewDecoder(resp.Body).Decode(&v)
	return true, v.Version >= version
}

func listenRetry(addr string) (net.Listener, error) {
	var err error
	for i := 0; i < 10; i++ {
		var ln net.Listener
		if ln, err = net.Listen("tcp", addr); err == nil {
			return ln, nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil, err
}

func takeOver(local string) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(local + "/api/version")
	if err != nil {
		return false
	}
	var v struct{ Version int }
	json.NewDecoder(resp.Body).Decode(&v)
	resp.Body.Close()
	if v.Version >= version && v.Version != 0 {
		return false
	}
	// Bring the older copy's data along, so a build in a new folder keeps everything.
	if r, err := c.Post(local+"/api/sync", "application/json", strings.NewReader(`{"docs":{}}`)); err == nil {
		var f struct {
			Docs map[string]doc `json:"docs"`
		}
		if json.NewDecoder(r.Body).Decode(&f) == nil {
			inherited = f.Docs
		}
		r.Body.Close()
	}
	if r, err := c.Post(local+"/api/quit", "text/plain", nil); err == nil {
		r.Body.Close()
	} else {
		return false
	}
	time.Sleep(1500 * time.Millisecond)
	return true
}

func isLocal(r *http.Request) bool {
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
