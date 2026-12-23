package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Google sign-in for YouTube stats. The OAuth client and tokens stay in files
// next to the app on the PC; phones ask the PC for the numbers.

type gClient struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

type gToken struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
	Expiry  int64  `json:"expiry"`
}

var (
	gMu       sync.Mutex
	gVerifier string
	gState    string
)

// Empty unless built with -tags personal; google-client.json next to the exe overrides it.
var gBuiltIn gClient

func gLoad(c *gClient) bool {
	if !readJSON(gFile("google-client.json"), c) || c.ID == "" {
		*c = gBuiltIn
	}
	return true
}

func gFile(n string) string { return filepath.Join(filepath.Dir(exePath), n) }

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

func writeJSONFile(path string, v any) error {
	b, _ := json.Marshal(v)
	return os.WriteFile(path, b, 0600)
}

func gRedirect() string { return fmt.Sprintf("http://127.0.0.1:%d/api/google/cb", port) }

func rnd(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func gTokenReq(form url.Values) (gToken, error) {
	var c gClient
	if !gLoad(&c) {
		return gToken{}, errors.New("no client")
	}
	form.Set("client_id", c.ID)
	form.Set("client_secret", c.Secret)
	r, err := http.PostForm("https://oauth2.googleapis.com/token", form)
	if err != nil {
		return gToken{}, err
	}
	defer r.Body.Close()
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int64  `json:"expires_in"`
		Err     string `json:"error_description"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&out)
	if r.StatusCode != 200 || out.Access == "" {
		if out.Err == "" {
			out.Err = r.Status
		}
		return gToken{}, errors.New(out.Err)
	}
	return gToken{Access: out.Access, Refresh: out.Refresh, Expiry: time.Now().Unix() + out.Expires - 60}, nil
}

func gAccess() (string, error) {
	gMu.Lock()
	defer gMu.Unlock()
	var t gToken
	if !readJSON(gFile("google-token.json"), &t) || t.Refresh == "" {
		return "", errors.New("signed out")
	}
	if t.Access != "" && time.Now().Unix() < t.Expiry {
		return t.Access, nil
	}
	n, err := gTokenReq(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	if err != nil {
		return "", fmt.Errorf("Google sign-in expired, sign in again (%v)", err)
	}
	t.Access, t.Expiry = n.Access, n.Expiry
	writeJSONFile(gFile("google-token.json"), t)
	return t.Access, nil
}

func gGet(tok, u string, v any) error {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if r.StatusCode != 200 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(b, &e)
		if e.Error.Message == "" {
			e.Error.Message = r.Status
		}
		return errors.New(e.Error.Message)
	}
	return json.Unmarshal(b, v)
}

// gStats returns the same shape the web app caches for API-key stats, plus 28-day analytics.
func gStats() (map[string]any, error) {
	tok, err := gAccess()
	if err != nil {
		return nil, err
	}
	const api = "https://www.googleapis.com/youtube/v3/"
	var ch struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title  string `json:"title"`
				Thumbs map[string]struct {
					URL string `json:"url"`
				} `json:"thumbnails"`
			} `json:"snippet"`
			Stats struct {
				Subs   string `json:"subscriberCount"`
				Views  string `json:"viewCount"`
				Videos string `json:"videoCount"`
				Hidden bool   `json:"hiddenSubscriberCount"`
			} `json:"statistics"`
			CD struct {
				Rel struct {
					Uploads string `json:"uploads"`
				} `json:"relatedPlaylists"`
			} `json:"contentDetails"`
		} `json:"items"`
	}
	if err := gGet(tok, api+"channels?part=snippet,statistics,contentDetails&mine=true", &ch); err != nil {
		return nil, err
	}
	if len(ch.Items) == 0 {
		return nil, errors.New("this Google account has no YouTube channel")
	}
	c := ch.Items[0]
	num := func(s string) int64 { var n int64; fmt.Sscan(s, &n); return n }
	out := map[string]any{"at": time.Now().UnixMilli(), "title": c.Snippet.Title, "thumb": c.Snippet.Thumbs["default"].URL,
		"views": num(c.Stats.Views), "videos": num(c.Stats.Videos), "google": true}
	if !c.Stats.Hidden {
		out["subs"] = num(c.Stats.Subs)
	}
	var pl struct {
		Items []struct {
			CD struct {
				VideoID string `json:"videoId"`
			} `json:"contentDetails"`
		} `json:"items"`
	}
	gGet(tok, api+"playlistItems?part=contentDetails&maxResults=12&playlistId="+url.QueryEscape(c.CD.Rel.Uploads), &pl)
	var ids []string
	for _, it := range pl.Items {
		ids = append(ids, it.CD.VideoID)
	}
	recent := []map[string]any{}
	if len(ids) > 0 {
		var vs struct {
			Items []struct {
				ID      string `json:"id"`
				Snippet struct {
					Title  string `json:"title"`
					At     string `json:"publishedAt"`
					Thumbs map[string]struct {
						URL string `json:"url"`
					} `json:"thumbnails"`
				} `json:"snippet"`
				Stats struct {
					V string `json:"viewCount"`
					L string `json:"likeCount"`
					C string `json:"commentCount"`
				} `json:"statistics"`
				CD struct {
					D string `json:"duration"`
				} `json:"contentDetails"`
			} `json:"items"`
		}
		gGet(tok, api+"videos?part=snippet,statistics,contentDetails&id="+strings.Join(ids, ","), &vs)
		for _, v := range vs.Items {
			recent = append(recent, map[string]any{"id": v.ID, "t": v.Snippet.Title, "at": v.Snippet.At, "th": v.Snippet.Thumbs["medium"].URL,
				"v": num(v.Stats.V), "l": num(v.Stats.L), "c": num(v.Stats.C), "d": v.CD.D})
		}
	}
	out["recent"] = recent
	end := time.Now().Format("2006-01-02")
	start := time.Now().AddDate(0, 0, -28).Format("2006-01-02")
	var rep struct {
		Rows [][]float64 `json:"rows"`
	}
	if gGet(tok, "https://youtubeanalytics.googleapis.com/v2/reports?ids=channel==MINE&startDate="+start+"&endDate="+end+
		"&metrics=views,estimatedMinutesWatched,averageViewDuration,subscribersGained,subscribersLost", &rep) == nil && len(rep.Rows) > 0 && len(rep.Rows[0]) == 5 {
		r := rep.Rows[0]
		out["a28"] = map[string]any{"views": r[0], "mins": r[1], "avg": r[2], "gain": r[3], "lost": r[4]}
	}
	return out, nil
}

const gDonePage = `<!DOCTYPE html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>WaveFlow</title>
<body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#e6edf4;font:18px system-ui,sans-serif;color:#22262e"><div style="text-align:center;max-width:420px;padding:24px">
<h1 style="font-size:28px;margin:0 0 8px">%s</h1><p>%s</p></div></body>`

func googleRoutes(mux *http.ServeMux) {
	local := func(r *http.Request) bool { return isLocal(r) && r.TLS == nil }
	mux.HandleFunc("/api/google/status", func(w http.ResponseWriter, r *http.Request) {
		var c gClient
		var t gToken
		writeJSON(w, map[string]any{"client": gLoad(&c) && c.ID != "",
			"signedIn": readJSON(gFile("google-token.json"), &t) && t.Refresh != "", "redirect": gRedirect()})
	})
	mux.HandleFunc("/api/google/client", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !local(r) {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		var c gClient
		if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&c) != nil || !strings.HasSuffix(c.ID, ".apps.googleusercontent.com") || c.Secret == "" {
			http.Error(w, "That doesn't look like a Google OAuth client.", 400)
			return
		}
		writeJSONFile(gFile("google-client.json"), c)
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/google/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !local(r) {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		var c gClient
		if !gLoad(&c) {
			http.Error(w, "Add your Google client first.", 400)
			return
		}
		gMu.Lock()
		gVerifier, gState = rnd(48), rnd(18)
		sum := sha256.Sum256([]byte(gVerifier))
		u := "https://accounts.google.com/o/oauth2/v2/auth?" + url.Values{
			"client_id": {c.ID}, "redirect_uri": {gRedirect()}, "response_type": {"code"},
			"scope":                 {"https://www.googleapis.com/auth/youtube.readonly https://www.googleapis.com/auth/yt-analytics.readonly"},
			"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
			"code_challenge_method": {"S256"}, "state": {gState}, "access_type": {"offline"}, "prompt": {"consent"},
		}.Encode()
		gMu.Unlock()
		openURL(u)
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/google/cb", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		q := r.URL.Query()
		gMu.Lock()
		ok := local(r) && gState != "" && q.Get("state") == gState
		ver := gVerifier
		gState = ""
		gMu.Unlock()
		if !ok || q.Get("code") == "" {
			fmt.Fprintf(w, gDonePage, "Sign-in didn't finish", "Go back to WaveFlow and press Sign in with Google again.")
			return
		}
		t, err := gTokenReq(url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "code_verifier": {ver}, "redirect_uri": {gRedirect()}})
		if err != nil || t.Refresh == "" {
			fmt.Fprintf(w, gDonePage, "Sign-in didn't finish", "Google said: "+htmlEsc(fmt.Sprint(err))+". Go back to WaveFlow and try again.")
			return
		}
		gMu.Lock()
		writeJSONFile(gFile("google-token.json"), t)
		gMu.Unlock()
		fmt.Fprintf(w, gDonePage, "You're signed in", "You can close this tab. WaveFlow is loading your channel's stats now.")
	})
	mux.HandleFunc("/api/google/signout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !local(r) {
			http.Error(w, "only from this PC", http.StatusForbidden)
			return
		}
		os.Remove(gFile("google-token.json"))
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/yt", func(w http.ResponseWriter, r *http.Request) {
		out, err := gStats()
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(502)
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, out)
	})
}

func htmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
