package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"auto-check-in/internal/domain"
)

// Retain only the validator, never an account list. No-op queue polls do not
// bump the revision. A day boundary or cooldown expiry also invalidates it.
type accountTag struct {
	revision    uint64
	from, until time.Time
	etag        string
}

func (a *API) listAccounts(w http.ResponseWriter, r *http.Request) {
	repo := a.service.Repo
	source, cacheable := repo.(interface{ Revision() uint64 })
	now := time.Now().UTC()
	day, end := domain.DayBounds(now)
	tag := accountTag{from: now, until: end}
	if cacheable {
		tag.revision = source.Revision()
		if old := a.accounts.Load(); old != nil && old.revision == tag.revision && !now.Before(old.from) && now.Before(old.until) && notModified(w, r, old.etag) {
			return
		}
	}
	accounts, err := repo.Accounts(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	respondSnapshot(w, r, accounts, day.Format("2006-01-02"))
	if !cacheable || source.Revision() != tag.revision {
		return
	}
	for _, account := range accounts {
		if t := account.RetryNotBefore; t != nil && t.After(now) && t.Before(tag.until) {
			tag.until = *t
		}
	}
	tag.etag = w.Header().Get("ETag")
	if tag.etag != "" {
		a.accounts.Store(&tag)
	}
}

// Conditional reads keep full-list API compatibility while eliminating unchanged
// payload transfer and client parsing. scope invalidates date-derived UI state.
func respondSnapshot(w http.ResponseWriter, r *http.Request, value any, scope string) {
	body, err := json.Marshal(value)
	if err != nil {
		writeError(w, 500, "snapshot", "无法读取当前状态")
		return
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte(scope))
	_, _ = hash.Write(body)
	etag := `"` + hex.EncodeToString(hash.Sum(nil)) + `"`
	if notModified(w, r, etag) {
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(body, '\n'))
}

func notModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	for _, candidate := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == etag {
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusNotModified)
			return true
		}
	}
	return false
}
