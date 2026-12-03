package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	chromeVersionURL = "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions.json"
	chromeVersionRe  = regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`)
)

const (
	chromeVersionCacheKey = "songsterr:chrome-version"
	chromeVersionTTL      = 72 * time.Hour
	chromeVersionFallback = "157.0.0.0"
	// A failed lookup keeps the fallback for an hour only, then tries again.
	chromeVersionFallbackTTL = time.Hour
)

// chromeVersionFresh reports whether a cached version is still good to use.
func chromeVersionFresh(v, at string) bool {
	if !chromeVersionRe.MatchString(v) {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return false
	}
	ttl := chromeVersionTTL
	if v == chromeVersionFallback {
		ttl = chromeVersionFallbackTTL
	}
	return time.Since(t) < ttl
}

func (s *Server) chromeVersion(ctx context.Context) string {
	if v, at, ok := s.store.CacheGet(ctx, chromeVersionCacheKey); ok && chromeVersionFresh(v, at) {
		return v
	}
	s.chromeVersionMu.Lock()
	defer s.chromeVersionMu.Unlock()
	if v, at, ok := s.store.CacheGet(ctx, chromeVersionCacheKey); ok && chromeVersionFresh(v, at) {
		return v
	}
	v := chromeVersionFallback
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, chromeVersionURL, nil)
	if err == nil {
		res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err == nil {
			defer res.Body.Close()
			if res.StatusCode == http.StatusOK {
				var payload struct {
					Channels struct {
						Stable struct {
							Version string `json:"version"`
						} `json:"Stable"`
					} `json:"channels"`
				}
				if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&payload); err == nil {
					if candidate := strings.TrimSpace(payload.Channels.Stable.Version); chromeVersionRe.MatchString(candidate) {
						v = candidate
					}
				}
			}
		}
	}
	if err := s.store.CachePut(ctx, chromeVersionCacheKey, v); err != nil {
		s.log.Warn("could not cache Chrome version", "error", err)
	}
	return v
}

// songsterrUserAgent is an ordinary browser's User-Agent. Songsterr
// turned away anything that named itself a bot ("HeadlessChrome", the
// app's name) with HTTP 403 before even showing its captcha gate.
func (s *Server) songsterrUserAgent(ctx context.Context) string {
	return "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + s.chromeVersion(ctx) + " Safari/537.36"
}
