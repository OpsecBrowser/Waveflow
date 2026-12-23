package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const releaseURL = "https://github.com/OpsecBrowser/waveflow/releases/latest/download/"

type release struct {
	Code   int    `json:"code"`
	Name   string `json:"name"`
	Notes  string `json:"notes"`
	WinSHA string `json:"winSha256"`
}

func latest() (release, error) {
	var v release
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(releaseURL + "version.json")
	if err != nil {
		return v, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return v, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	return v, json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v)
}

func updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/update", func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) || r.TLS != nil {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		v, err := latest()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, map[string]any{"newer": v.Code > version, "name": v.Name, "notes": v.Notes})
			return
		}
		// The custom header keeps other websites from starting an update.
		if r.Header.Get("X-WaveFlow") == "" || v.Code <= version {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		p, err := downloadSetup(v.WinSHA)
		if err == nil {
			err = runSetup(p)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
}

func downloadSetup(want string) (string, error) {
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Get(releaseURL + "WaveFlow-Setup.exe")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("GitHub answered %s", resp.Status)
	}
	dir, err := os.MkdirTemp("", "waveflow")
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "WaveFlow-Setup.exe")
	f, err := os.Create(p)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		err = fmt.Errorf("the download was damaged")
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return p, nil
}

// prepInstall runs from the installer before it copies the new exe: it closes the
// running copy and brings the data and phone pairing from an older folder along.
func prepInstall(dest, local string) {
	from := ""
	c := &http.Client{Timeout: 2 * time.Second}
	if running, _ := probe(local); running {
		if r, err := c.Get(local + "/api/dev"); err == nil {
			var v struct{ Dir string }
			json.NewDecoder(r.Body).Decode(&v)
			r.Body.Close()
			from = v.Dir
		}
		if r, err := c.Post(local+"/api/quit", "text/plain", nil); err == nil {
			r.Body.Close()
		}
		time.Sleep(1500 * time.Millisecond)
	}
	if from == "" {
		from = shortcutDir()
	}
	os.MkdirAll(dest, 0755)
	if from != "" && !samePath(from, dest) {
		bringAlong(from, dest)
	}
	exe := filepath.Join(dest, "WaveFlow.exe")
	for i := 0; i < 20; i++ {
		f, err := os.OpenFile(exe, os.O_RDWR, 0)
		if err == nil {
			f.Close()
		}
		if err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	if autostartOn() {
		exePath = exe
		setAutostart(true)
	}
}

func samePath(a, b string) bool {
	x, e1 := os.Stat(a)
	y, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(x, y)
}

var exeInLink = regexp.MustCompile(`(?i)[a-z]:\\[^\x00"<>|]*?WaveFlow\.exe`)

// shortcutDir finds the older install through its shortcut or its start-with-Windows script.
func shortcutDir() string {
	for _, p := range append(shortcutPaths(), startupFile()) {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, s := range []string{string(b), strings.ReplaceAll(string(b), "\x00", "")} {
			if m := exeInLink.FindString(s); m != "" {
				if d := filepath.Dir(m); d != "" {
					if _, err := os.Stat(filepath.Join(d, "planner-data.json")); err == nil {
						return d
					}
				}
			}
		}
	}
	return ""
}

func readDocs(p string) map[string]doc {
	var f struct {
		Docs map[string]doc `json:"docs"`
	}
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &f) != nil {
		return nil
	}
	return f.Docs
}

func bringAlong(from, dest string) {
	old, target := readDocs(filepath.Join(from, "planner-data.json")), filepath.Join(dest, "planner-data.json")
	if old != nil {
		cur := readDocs(target)
		for id, d := range cur {
			if o, ok := old[id]; !ok || d.T > o.T {
				old[id] = d
			}
		}
		if b, err := json.Marshal(map[string]any{"docs": old}); err == nil {
			os.WriteFile(target, b, 0644)
		}
	}
	// The Google client can sit in a neighbour of the old folder, since every version used to get its own.
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(from), "*", "google-client.json")); len(m) > 0 {
		if b, err := os.ReadFile(m[len(m)-1]); err == nil {
			if _, err := os.Stat(filepath.Join(dest, "google-client.json")); err != nil {
				os.WriteFile(filepath.Join(dest, "google-client.json"), b, 0600)
			}
		}
	}
	names := []string{"google-client.json", "google-token.json", "overlay-pos.txt"}
	if _, err := os.Stat(filepath.Join(dest, "planner-pairing.txt")); err != nil {
		names = append(names, "planner-cert.pem", "planner-key.pem", "planner-pairing.txt")
	}
	if l, err := os.ReadDir(filepath.Join(from, "Backups")); err == nil {
		os.MkdirAll(filepath.Join(dest, "Backups"), 0755)
		for _, e := range l {
			if !e.IsDir() {
				names = append(names, filepath.Join("Backups", e.Name()))
			}
		}
	}
	for _, n := range names {
		t := filepath.Join(dest, n)
		if _, err := os.Stat(t); err == nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(from, n)); err == nil {
			os.WriteFile(t, b, 0600)
		}
	}
}
