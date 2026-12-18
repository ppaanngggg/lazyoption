package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	authCookieName       = "lazyoption_session"
	authCookieMaxAgeSec  = 30 * 24 * 3600
	loginRateWindow      = 5 * time.Minute
	loginRateMaxFailures = 10
)

// Options configures optional HTTP server settings.
type Options struct {
	AuthToken string
}

type loginRateLimiter struct {
	mu       sync.Mutex
	failures map[string][]time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		failures: make(map[string][]time.Time),
	}
}

func (l *loginRateLimiter) allow(ip string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-loginRateWindow)
	recent := pruneTimestamps(l.failures[ip], cutoff)
	if len(recent) == 0 {
		delete(l.failures, ip)
		return true, 0
	}
	l.failures[ip] = recent
	if len(recent) >= loginRateMaxFailures {
		retryAfter := recent[0].Add(loginRateWindow).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}
	return true, 0
}

func (l *loginRateLimiter) recordFailure(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-loginRateWindow)
	if len(l.failures) > 256 {
		for k, ts := range l.failures {
			pruned := pruneTimestamps(ts, cutoff)
			if len(pruned) == 0 {
				delete(l.failures, k)
			} else {
				l.failures[k] = pruned
			}
		}
	}
	recent := pruneTimestamps(l.failures[ip], cutoff)
	l.failures[ip] = append(recent, now)
}

func (l *loginRateLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, ip)
}

func pruneTimestamps(ts []time.Time, cutoff time.Time) []time.Time {
	if len(ts) == 0 {
		return nil
	}
	idx := 0
	for idx < len(ts) && ts[idx].Before(cutoff) {
		idx++
	}
	if idx == 0 {
		return ts
	}
	if idx >= len(ts) {
		return nil
	}
	out := make([]time.Time, len(ts)-idx)
	copy(out, ts[idx:])
	return out
}

func deriveSessionCookie(token string) string {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte("lazyoption-session-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func constantTimeTokenEqual(candidate, expected string) bool {
	if candidate == "" || expected == "" {
		return false
	}
	h1 := sha256.Sum256([]byte(candidate))
	h2 := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(h1[:], h2[:]) == 1
}

func isHTTPSRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	if s.authToken == "" {
		return true
	}
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); authz != "" {
		if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
			if constantTimeTokenEqual(strings.TrimSpace(authz[7:]), s.authToken) {
				return true
			}
		}
	}
	if hdr := strings.TrimSpace(r.Header.Get("X-Auth-Token")); hdr != "" {
		if constantTimeTokenEqual(hdr, s.authToken) {
			return true
		}
	}
	if c, err := r.Cookie(authCookieName); err == nil && c != nil {
		if constantTimeTokenEqual(strings.TrimSpace(c.Value), s.sessionDigest) {
			return true
		}
	}
	return false
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.isAuthenticated(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="LazyOption"`)
		writeError(w, http.StatusUnauthorized, "authentication required")
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_required": s.authToken != "",
		"authenticated": s.isAuthenticated(r),
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if s.authToken == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated": true,
		})
		return
	}

	ip := clientIP(r)
	now := time.Now()
	if s.loginLimiter != nil {
		if ok, retryAfter := s.loginLimiter.allow(ip, now); !ok {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, "too many failed login attempts, please try again later")
			return
		}
	}

	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	if !constantTimeTokenEqual(strings.TrimSpace(body.Token), s.authToken) {
		if s.loginLimiter != nil {
			s.loginLimiter.recordFailure(ip, now)
		}
		writeError(w, http.StatusUnauthorized, "invalid access token")
		return
	}

	if s.loginLimiter != nil {
		s.loginLimiter.reset(ip)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    s.sessionDigest,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   authCookieMaxAgeSec,
		Secure:   isHTTPSRequest(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Secure:   isHTTPSRequest(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": false,
	})
}
