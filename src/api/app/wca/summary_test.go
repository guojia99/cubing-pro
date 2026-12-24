package wca

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

type summaryStub struct {
	wca.WCA
	id   string
	year int
	err  error
}

func (s *summaryStub) GetPlayerSummary(_ context.Context, _ *gorm.DB, id string, year int) (*types.PlayerSummary, error) {
	s.id, s.year = id, year
	return &types.PlayerSummary{WcaID: id, Year: year}, s.err
}

func TestPlayerSummaryHiddenHandler(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString("MjAxNlhVV0UwMg==")
	if err != nil {
		t.Fatal(err)
	}
	id := string(raw)
	stub := &summaryStub{}
	router := gin.New()
	router.GET("/:wcaID", PlayerSummary(&svc.Svc{Wca: stub}))
	for _, path := range []string{id, strings.ToLower(id) + "?year=2020", "%20" + id + "%20?year=invalid"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+path, nil))
		if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 || stub.id != "" {
			t.Fatal("expected an empty 404 before loading the summary")
		}
	}
}

func TestPlayerSummaryHandler(t *testing.T) {
	current := time.Now().Year()
	for _, test := range []struct {
		path         string
		err          error
		status, year int
	}{
		{"/2018guoz01", nil, 200, current},
		{"/2018GUOZ01?year=2021", nil, 200, 2021},
		{"/unknown", nil, 400, 0},
		{"/2018GUOZ01?year=1981", nil, 400, 0},
		{"/2018GUOZ01?year=oops", nil, 400, 0},
		{"/2018GUOZ01?year=" + strconv.Itoa(current+1), nil, 400, 0},
		{"/2018GUOZ01", gorm.ErrRecordNotFound, 404, current},
		{"/2018GUOZ01", errors.New("unavailable"), 503, current},
	} {
		stub := &summaryStub{err: test.err}
		router := gin.New()
		router.GET("/:wcaID", PlayerSummary(&svc.Svc{Wca: stub}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, test.path, nil))
		if rec.Code != test.status || stub.year != test.year || (test.year != 0 && stub.id != "2018GUOZ01") {
			t.Errorf("%s: status %d, requested %q year %d", test.path, rec.Code, stub.id, stub.year)
		}
	}
}
