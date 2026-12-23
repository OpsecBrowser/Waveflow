package main

import (
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

type inspoVid struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    int64  `json:"at"`
	Thumb string `json:"thumb"`
	Views int64  `json:"views"`
}

type inspoFeed struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	Videos []inspoVid `json:"videos"`
}

var (
	inspoMu    sync.Mutex
	inspoCache = map[string]struct {
		at time.Time
		f  inspoFeed
	}{}
	inspoIDs = map[string]string{}
	reChanID = []*regexp.Regexp{
		regexp.MustCompile(`channel_id=(UC[0-9A-Za-z_-]{22})`),
		regexp.MustCompile(`"externalId":"(UC[0-9A-Za-z_-]{22})"`),
		regexp.MustCompile(`youtube\.com/channel/(UC[0-9A-Za-z_-]{22})`),
	}
	reChanPath = regexp.MustCompile(`/channel/(UC[0-9A-Za-z_-]{22})`)
	inspoHTTP  = &http.Client{Timeout: 12 * time.Second}
)

func inspoGet(u string) ([]byte, error) {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en")
	req.Header.Set("Cookie", "CONSENT=YES+1; SOCS=CAI")
	res, err := inspoHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 8<<20))
}

// youtubeID turns any YouTube channel link (@handle, /channel/, /c/, /user/) into its UC... id.
func youtubeID(raw string) (string, error) {
	if m := reChanPath.FindStringSubmatch(raw); m != nil {
		return m[1], nil
	}
	p, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.Contains(p.Host, "youtube.com") {
		return "", errors.New("not a YouTube channel link")
	}
	key := strings.ToLower(strings.TrimSuffix(p.Path, "/"))
	inspoMu.Lock()
	id := inspoIDs[key]
	inspoMu.Unlock()
	if id != "" {
		return id, nil
	}
	seg := strings.Split(strings.Trim(p.Path, "/"), "/")
	path := "/" + seg[0]
	if (seg[0] == "c" || seg[0] == "user") && len(seg) > 1 {
		path += "/" + seg[1]
	}
	b, err := inspoGet("https://www.youtube.com" + path)
	if err != nil {
		return "", err
	}
	for _, re := range reChanID {
		if m := re.FindSubmatch(b); m != nil {
			inspoMu.Lock()
			inspoIDs[key] = string(m[1])
			inspoMu.Unlock()
			return string(m[1]), nil
		}
	}
	return "", errors.New("couldn't find that channel")
}

type ytAtom struct {
	Title   string `xml:"title"`
	Entries []struct {
		VideoID   string `xml:"videoId"`
		Title     string `xml:"title"`
		Published string `xml:"published"`
		Group     struct {
			Thumb struct {
				URL string `xml:"url,attr"`
			} `xml:"thumbnail"`
			Community struct {
				Stats struct {
					Views int64 `xml:"views,attr"`
				} `xml:"statistics"`
			} `xml:"community"`
		} `xml:"group"`
	} `xml:"entry"`
}

func parseYTFeed(b []byte) (inspoFeed, error) {
	var a ytAtom
	if err := xml.Unmarshal(b, &a); err != nil {
		return inspoFeed{}, err
	}
	f := inspoFeed{Name: a.Title}
	for _, e := range a.Entries {
		t, _ := time.Parse(time.RFC3339, e.Published)
		f.Videos = append(f.Videos, inspoVid{ID: e.VideoID, Title: e.Title, At: t.UnixMilli(), Thumb: e.Group.Thumb.URL, Views: e.Group.Community.Stats.Views})
	}
	return f, nil
}

func inspoFetch(raw string) (inspoFeed, error) {
	id, err := youtubeID(raw)
	if err != nil {
		return inspoFeed{}, err
	}
	inspoMu.Lock()
	c, ok := inspoCache[id]
	inspoMu.Unlock()
	if ok && time.Since(c.at) < 20*time.Minute {
		return c.f, nil
	}
	b, err := inspoGet("https://www.youtube.com/feeds/videos.xml?channel_id=" + id)
	if err != nil {
		return inspoFeed{}, err
	}
	f, err := parseYTFeed(b)
	if err != nil {
		return inspoFeed{}, err
	}
	f.ID = id
	inspoMu.Lock()
	inspoCache[id] = struct {
		at time.Time
		f  inspoFeed
	}{time.Now(), f}
	inspoMu.Unlock()
	return f, nil
}

func inspoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/inspo", func(w http.ResponseWriter, r *http.Request) {
		f, err := inspoFetch(r.URL.Query().Get("u"))
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(502)
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, f)
	})
}
