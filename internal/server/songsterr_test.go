package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSongsterrSummary(t *testing.T) {
	r := summarize(songsterrSong{SongID: 455118, Artist: "Metallica", Title: "Master of Puppets", Tracks: []songsterrTrack{
		{InstrumentID: 67, Instrument: "Baritone Sax", Views: 2000},
		{InstrumentID: 30, Instrument: "Distortion Guitar", Views: 195757, Tuning: []int{64, 59, 55, 50, 45, 40}, Difficulty: 4},
		{InstrumentID: 30, Instrument: "Distortion Guitar", Views: 3275, Tuning: []int{64, 59, 55, 50, 45, 38}, Difficulty: 7},
		{InstrumentID: 33, Instrument: "Electric Bass (finger)", Views: 900},
		{InstrumentID: 1024, Instrument: "Drums", Views: 500},
	}})
	if r.Guitars != 2 || !r.Bass || !r.Drums || r.Difficulty != 4 || len(r.Tuning) != 6 || r.Tuning[5] != 40 {
		t.Fatalf("summary = %+v", r)
	}
	if r.URL != "https://www.songsterr.com/a/wsa/metallica-master-of-puppets-tab-s455118" || songsterrURL.FindStringSubmatch(r.URL)[1] != "455118" {
		t.Fatalf("url = %s", r.URL)
	}
	if u := songsterrTabURL(7, "Björk", "Jóga!"); songsterrURL.FindStringSubmatch(u) == nil {
		t.Fatalf("odd names must still give an address the importer takes: %s", u)
	}
}

func TestSongsterrUploadKeepsOrigin(t *testing.T) {
	a := newApp(t, nil)
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	fw, _ := mw.CreateFormFile("file", "Metallica - One.gp")
	_, _ = fw.Write([]byte(tex("", "")))
	_ = mw.WriteField("songsterr_url", "https://www.songsterr.com/a/wsa/metallica-one-tab-s23")
	_ = mw.WriteField("title", "One")
	_ = mw.WriteField("artist", "Metallica")
	_ = mw.Close()
	req, _ := http.NewRequest("POST", a.url+"/api/v1/tabs", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	code, raw := a.do(req, a.alice)
	var res map[string]any
	_ = json.Unmarshal(raw, &res)
	tab := firstAdded(t, res)
	if code != 201 || tab["source"] != "songsterr" || tab["origin_url"] != "https://www.songsterr.com/a/wsa/metallica-one-tab-s23" || tab["title"] != "One" || tab["artist"] != "Metallica" {
		t.Fatalf("songsterr upload = %d %v", code, tab)
	}
	// a made-up address is refused
	b.Reset()
	mw = multipart.NewWriter(&b)
	fw, _ = mw.CreateFormFile("file", "x.gp")
	_, _ = fw.Write([]byte(tex("X", "Y")))
	_ = mw.WriteField("songsterr_url", "https://evil.example/a/wsa/x-tab-s1")
	_ = mw.Close()
	req, _ = http.NewRequest("POST", a.url+"/api/v1/tabs", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if code, _ := a.do(req, a.alice); code != 400 {
		t.Fatalf("foreign address accepted: %d", code)
	}
	a.expect(400, a.alice, "GET", "/api/v1/songsterr/part?song=1&revision=2&image=../../etc&part=0", nil)
	a.expect(400, a.alice, "GET", "/api/v1/songsterr/song?url=https://example.com/", nil)
}

func TestSongsterrChromeVersionCached(t *testing.T) {
	a := newApp(t, nil)
	old := chromeVersionURL
	t.Cleanup(func() { chromeVersionURL = old })
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"channels":{"Stable":{"version":"158.0.8127.36"}}}`)
	}))
	defer srv.Close()
	chromeVersionURL = srv.URL
	for i := 0; i < 3; i++ {
		if ua := a.s.songsterrUserAgent(context.Background()); !strings.Contains(ua, "HeadlessChrome/158.0.8127.36") {
			t.Fatalf("user agent = %q", ua)
		}
	}
	if calls != 1 {
		t.Fatalf("fetched %d times, want 1", calls)
	}
}

func TestSongsterrChromeVersionFallback(t *testing.T) {
	a := newApp(t, nil)
	old := chromeVersionURL
	t.Cleanup(func() { chromeVersionURL = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	chromeVersionURL = srv.URL
	if ua := a.s.songsterrUserAgent(context.Background()); !strings.Contains(ua, "HeadlessChrome/"+chromeVersionFallback) {
		t.Fatalf("user agent = %q", ua)
	}
}

func TestSongsterrChromeVersionFallbackRetriedAfterAnHour(t *testing.T) {
	a := newApp(t, nil)
	old := chromeVersionURL
	t.Cleanup(func() { chromeVersionURL = old })
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, `{"channels":{"Stable":{"version":"158.0.8127.36"}}}`)
	}))
	defer srv.Close()
	chromeVersionURL = srv.URL
	ctx := context.Background()
	age := func(d time.Duration) {
		if _, err := a.s.store.DB.ExecContext(ctx, `UPDATE cache SET fetched_at = ? WHERE key = ?`, time.Now().Add(-d).UTC().Format(time.RFC3339Nano), chromeVersionCacheKey); err != nil {
			t.Fatal(err)
		}
	}
	if v := a.s.chromeVersion(ctx); v != chromeVersionFallback {
		t.Fatalf("version = %q, want fallback", v)
	}
	up.Store(true)
	age(30 * time.Minute) // the fallback is kept within the hour
	if v := a.s.chromeVersion(ctx); v != chromeVersionFallback {
		t.Fatalf("version = %q, want fallback still cached", v)
	}
	age(61 * time.Minute) // and looked up again after it
	if v := a.s.chromeVersion(ctx); v != "158.0.8127.36" {
		t.Fatalf("version = %q, want fresh lookup", v)
	}
	up.Store(false)
	age(2 * time.Hour) // a real version stays for 72 hours
	if v := a.s.chromeVersion(ctx); v != "158.0.8127.36" {
		t.Fatalf("version = %q, want cached real version", v)
	}
}
