package wca

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

type playerSearchStub struct {
	wca.WCA
	page, size int
}

func (s *playerSearchStub) SearchPlayers(_ context.Context, query string, page, size int) ([]types.Person, int, error) {
	s.page, s.size = page, size
	if query == "failed" {
		return nil, 0, errors.New("database unavailable")
	}
	return []types.Person{}, 0, nil
}

func TestPlayersHandler(t *testing.T) {
	for _, tc := range []struct {
		path               string
		status, page, size int
		body               string
	}{
		{"/2018guoz0x", 200, 0, 0, `[]`},
		{"/2018guoz0x?page=2&size=20", 200, 2, 20, `{"data":[],"total":0}`},
		{"/missing?size=50", 200, 1, 50, `{"data":[],"total":0}`},
		{"/missing?page=1", 200, 1, 10, `{"data":[],"total":0}`},
		{"/missing?page=0", 400, 0, 0, ""},
		{"/missing?size=101", 400, 0, 0, ""},
		{"/failed", 503, 0, 0, ""},
	} {
		stub := &playerSearchStub{}
		router := gin.New()
		router.GET("/:name", Players(&svc.Svc{Wca: stub}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.status || stub.page != tc.page || stub.size != tc.size || (tc.body != "" && rec.Body.String() != tc.body) {
			t.Errorf("%s: HTTP %d, page %d size %d, %s", tc.path, rec.Code, stub.page, stub.size, rec.Body)
		}
	}
}
