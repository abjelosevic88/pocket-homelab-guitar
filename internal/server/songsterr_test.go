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

func TestSongsterrSongFromMetaAPI(t *testing.T) {
	a := newApp(t, nil)
	old := songsterrMetaURL
	t.Cleanup(func() { songsterrMetaURL = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); !strings.Contains(ua, "Chrome/") || strings.Contains(ua, "Headless") {
			t.Errorf("user agent = %q, want a plain browser's", ua)
		}
		if strings.HasSuffix(r.URL.Path, "/999999999") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"ERR_NOT_FOUND","error":"Not Found"}`)
			return
		}
		_, _ = io.WriteString(w, `{"songId":27,"revisionId":10614551,"image":"ta.tpg38o.n0000000000.E2EnvAPy6M9_7MWgk3tqL5.v0-3-2-0Ci2PA5Hchb_D0Ag",
			"title":" Stairway to Heaven ","artist":" Led Zeppelin ",
			"tracks":[{"instrumentId":25,"instrument":"Acoustic Guitar (steel)","name":"Jimmy Page","tuning":[64,59,55,50,45,40],"hash":"guitar_nFdEB7Nk"},
			          {"instrumentId":1024,"instrument":"Drums","name":"John Bonham","hash":"drum_X"}]}`)
	}))
	defer srv.Close()
	songsterrMetaURL = srv.URL + "/api/meta/%d"
	req, _ := http.NewRequest("GET", a.url+"/api/v1/songsterr/song?url=https://www.songsterr.com/a/wsa/led-zeppelin-stairway-to-heaven-tab-s27", nil)
	code, raw := a.do(req, a.alice)
	if code != 200 {
		t.Fatalf("status = %d, body = %s", code, raw)
	}
	var song struct {
		SongID     int64            `json:"song_id"`
		RevisionID int64            `json:"revision_id"`
		Image      string           `json:"image"`
		Title      string           `json:"title"`
		Artist     string           `json:"artist"`
		Tracks     []map[string]any `json:"tracks"`
	}
	if err := json.Unmarshal(raw, &song); err != nil {
		t.Fatal(err)
	}
	if song.SongID != 27 || song.RevisionID != 10614551 || song.Image == "" || song.Title != "Stairway to Heaven" || song.Artist != "Led Zeppelin" || len(song.Tracks) != 2 {
		t.Fatalf("song = %+v", song)
	}
	// each track carries its place in the list: the converter addresses parts by it
	for i, want := range []float64{0, 1} {
		if song.Tracks[i]["partId"] != want {
			t.Fatalf("track %d partId = %v", i, song.Tracks[i]["partId"])
		}
	}
	// a song the meta API does not know still reads as Songsterr's fault
	a.expect(502, a.alice, "GET", "/api/v1/songsterr/song?url=https://www.songsterr.com/a/wsa/ghost-song-tab-s999999999", nil)
}

func TestSongsterrSongOddTracksAndIds(t *testing.T) {
	a := newApp(t, nil)
	old := songsterrMetaURL
	t.Cleanup(func() { songsterrMetaURL = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/88888"): // a tracks list that is not a list must not crash the handler
			_, _ = io.WriteString(w, `{"revisionId":2,"image":"guitar_nFdEB7Nk","title":"T","artist":"A","tracks":{"a":1}}`)
		case strings.HasSuffix(r.URL.Path, "/88889"): // a partId Songsterr did send wins over the list position; nulls are skipped
			_, _ = io.WriteString(w, `{"revisionId":2,"image":"guitar_nFdEB7Nk","title":"T","artist":"A",
				"tracks":[null,{"instrumentId":25,"partId":5},{"instrumentId":1024}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"ERR_NOT_FOUND","error":"Not Found"}`)
		}
	}))
	defer srv.Close()
	songsterrMetaURL = srv.URL + "/api/meta/%d"
	req, _ := http.NewRequest("GET", a.url+"/api/v1/songsterr/song?url=https://www.songsterr.com/a/wsa/x-x-tab-s88889", nil)
	code, raw := a.do(req, a.alice)
	if code != 200 {
		t.Fatalf("status = %d, body = %s", code, raw)
	}
	var song struct {
		Tracks []map[string]any `json:"tracks"`
	}
	if err := json.Unmarshal(raw, &song); err != nil {
		t.Fatal(err)
	}
	if len(song.Tracks) != 2 || song.Tracks[0]["partId"] != float64(5) || song.Tracks[1]["partId"] != float64(2) {
		t.Fatalf("tracks = %+v", song.Tracks)
	}
	// a null tracks list is Songsterr's fault, not a panic
	a.expect(502, a.alice, "GET", "/api/v1/songsterr/song?url=https://www.songsterr.com/a/wsa/x-x-tab-s88888", nil)
	// a made-up song number is refused before any request
	a.expect(400, a.alice, "GET", "/api/v1/songsterr/song?url=https://www.songsterr.com/a/wsa/x-x-tab-s0", nil)
}

func TestSongsterrImageValidation(t *testing.T) {
	// Songsterr's image names have dots in them now
	if !validSongsterrImage("ta.tpg38o.n0000000000.E2EnvAPy6M9_7MWgk3tqL5.v0-3-2-0Ci2PA5Hchb_D0Ag") {
		t.Fatal("real image name refused")
	}
	for _, bad := range []string{"../../etc/passwd", "a..b", "", "x/y", strings.Repeat("a", 141)} {
		if validSongsterrImage(bad) {
			t.Fatalf("accepted %q", bad)
		}
	}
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
		if ua := a.s.songsterrUserAgent(context.Background()); !strings.Contains(ua, "Chrome/158.0.8127.36 Safari/537.36") {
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
	if ua := a.s.songsterrUserAgent(context.Background()); !strings.Contains(ua, "Chrome/"+chromeVersionFallback+" Safari/537.36") {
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
