package wca

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
)

type scrambleStub struct {
	wca.WCA
	query string
	err   error
}

func (s *scrambleStub) SearchCompetitions(_ context.Context, q string) ([]wca.CompetitionOption, error) {
	s.query = q
	return []wca.CompetitionOption{{ID: "Open2026", Name: "Test Open"}}, s.err
}

func (s *scrambleStub) PublishedScrambles(_ context.Context, id, event, round string) (wca.ScrambleSet, error) {
	s.query = strings.Join([]string{id, event, round}, "/")
	return wca.ScrambleSet{Competition: id, Event: event, Round: round, Scrambles: []wca.PublishedScramble{{Group: "B", Number: 2, Extra: true, Moves: "R U"}}}, s.err
}

func TestPublishedScramblesHandlers(t *testing.T) {
	for _, tc := range []struct {
		path, query string
		status      int
		content     string
	}{
		{"/?q=%20Test%20Open%20", "Test Open", 200, `"id":"Open2026"`},
		{"/?q=%20", "", 400, "invalid"},
		{"/?q=Test", "Test", 503, "unavailable"},
		{"/Open2026/scrambles?event=555", "Open2026/555/", 200, `"round":""`},
		{"/Open2026/scrambles?event=555&round=d", "Open2026/555/d", 200, `"extra":true`},
		{"/Open2026/scrambles?event=555&round=d", "Open2026/555/d", 503, "unavailable"},
		{"/Open2026/scrambles?round=f", "", 400, "invalid"},
		{"/Open2026/scrambles?event=333&round=%20", "", 400, "invalid"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			stub := &scrambleStub{}
			if tc.status == 503 {
				stub.err = errors.New("internal failure")
			}
			service := &svc.Svc{Wca: stub}
			router := gin.New()
			router.GET("/", SearchCompetitions(service))
			router.GET("/:competitionID/scrambles", PublishedScrambles(service))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if stub.query != tc.query || rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.content) || strings.Contains(rec.Body.String(), "internal failure") {
				t.Fatalf("query %q, response %d %s", stub.query, rec.Code, rec.Body.String())
			}
		})
	}
}
