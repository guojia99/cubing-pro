package wca

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
)

type ratingStub struct {
	wca.WCA
	status wca.RatingStatus
	err    error
}

func (s *ratingStub) RatingStatus() (wca.RatingStatus, error) {
	return s.status, s.err
}

func (s *ratingStub) GetRatingRankings(_ context.Context, q wca.RatingQuery) (*wca.RatingPage, error) {
	if q.View == "invalid" {
		return nil, wca.ErrRatingQuery
	}
	return &wca.RatingPage{RatingStatus: s.status, RatingQuery: q, Data: []wca.RatingRow{}}, s.err
}

func TestRatingHandlers(t *testing.T) {
	stub := &ratingStub{status: wca.RatingStatus{Status: "ready", AsOf: "2026-12-23"}}
	s := &svc.Svc{Wca: stub}
	router := gin.New()
	router.GET("/ratings", RatingRankings(s))
	router.GET("/ratings/status", RatingStatus(s))
	get := func(path string, code int) wca.RatingPage {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ratings"+path, nil))
		var page wca.RatingPage
		if rec.Code != code || json.Unmarshal(rec.Body.Bytes(), &page) != nil || strings.Contains(rec.Body.String(), "internal error") {
			t.Fatalf("%s: HTTP %d, %s", path, rec.Code, rec.Body)
		}
		return page
	}
	if p := get("", 200); p.View != "overview" || p.Scope != "world" || p.Page != 1 || p.Size != 24 || p.Data == nil {
		t.Fatalf("bad defaults: %+v", p)
	}
	p := get("?view=allEvents&events=333,222,444&scope=country&country=CN&page=2&size=12&q=Guo", 200)
	if !slices.Equal(p.Events, []string{"333", "222", "444"}) || p.Scope != "country" || p.Country != "CN" ||
		p.Page != 2 || p.Size != 12 || p.Search != "Guo" {
		t.Fatalf("bad filters: %+v", p)
	}
	for _, query := range []string{"?view=invalid", "?page=xyz", "?events=", "?events=333,222,444&events=555"} {
		get(query, 400)
	}
	for _, path := range []string{"", "/status"} {
		stub.status = wca.RatingStatus{Status: "building", PendingAsOf: "2026-12-24"}
		stub.err = wca.ErrRatingsUnavailable
		if p := get(path, 503); p.Status != "building" || p.AsOf != "" {
			t.Fatalf("missing initial status: %+v", p)
		}
		stub.status.Status, stub.status.AsOf, stub.err = "failed", "2026-12-23", nil
		if p := get(path, 200); p.Status != "failed" || p.AsOf != "2026-12-23" || p.PendingAsOf != "2026-12-24" {
			t.Fatalf("missing fallback status: %+v", p)
		}
	}
	stub.err = errors.New("internal error")
	get("", 503)
}
