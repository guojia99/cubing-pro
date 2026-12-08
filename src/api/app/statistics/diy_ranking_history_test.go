package statistics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/convenient/job"
	"github.com/guojia99/cubing-pro/src/internel/database/model/system"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

type diyRankingHistoryFixture struct {
	wca.WCA
	podiumQuery types.DiyRankingPodiumQuery
}

func (*diyRankingHistoryFixture) GetDiyRankingRecordSummary(context.Context, []string) ([]types.DiyRankingRecordSummary, error) {
	return []types.DiyRankingRecordSummary{{EventID: "333", Single: []types.DiyRankingHistoricRecord{}, Average: []types.DiyRankingHistoricRecord{}}}, nil
}

func (*diyRankingHistoryFixture) GetDiyRankingRecordHistory(_ context.Context, ids []string, _ string, _ bool) ([]types.DiyRankingHistoricRecord, error) {
	rows := make([]types.DiyRankingHistoricRecord, 125)
	for i := range rows {
		rows[i] = types.DiyRankingHistoricRecord{
			DiyRankingCompetitionResult: types.DiyRankingCompetitionResult{ID: int64(i + 1), WcaID: ids[i%len(ids)]},
			Score:                       800 + i,
		}
	}
	return rows, nil
}

func (*diyRankingHistoryFixture) GetDiyRankingMonthlyTrend(context.Context, []string, string, bool) ([]types.DiyRankingMonthlyPoint, error) {
	return []types.DiyRankingMonthlyPoint{{Year: 2020, Month: 1, Mean: 900.5, Count: 2}}, nil
}

func (fixture *diyRankingHistoryFixture) GetDiyRankingPodiumStandings(_ context.Context, ids []string, query types.DiyRankingPodiumQuery) ([]types.DiyRankingPodiumStanding, error) {
	fixture.podiumQuery = query
	return []types.DiyRankingPodiumStanding{{WcaID: ids[0], Rank: 5, Gold: 2, Points: 6}}, nil
}

func (fixture *diyRankingHistoryFixture) GetDiyRankingPodiumResults(_ context.Context, ids []string, query types.DiyRankingPodiumQuery) ([]types.DiyRankingPodiumResult, int64, error) {
	fixture.podiumQuery = query
	return []types.DiyRankingPodiumResult{{DiyRankingCompetitionResult: types.DiyRankingCompetitionResult{WcaID: ids[0], ID: 1}, Pos: 1}}, 1, nil
}

func TestDiyRankingHistoryAPI(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&system.KeyValue{}); err != nil {
		t.Fatal(err)
	}
	ids := []string{"2020AAAA01", "2020BBBB01"}
	if err := system.SetKeyJSONValue(db, job.DiyRankingsKey, []string{"a"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := system.SetKeyJSONValue(db, "a", ids, "History board"); err != nil {
		t.Fatal(err)
	}
	fixture := &diyRankingHistoryFixture{}
	service := &svc.Svc{DB: db, Wca: fixture}
	router := gin.New()
	router.GET("/boards/:key/record_summary", DiyRankingRecordSummary(service))
	router.GET("/boards/:key/record_history", DiyRankingRecordHistory(service))
	router.GET("/boards/:key/monthly_trend", DiyRankingMonthlyTrend(service))
	router.GET("/boards/:key/podium_standings", DiyRankingPodiums(service, true))
	router.GET("/boards/:key/podiums", DiyRankingPodiums(service, false))
	get := func(path string, status int) json.RawMessage {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/boards/"+path, nil))
		if response.Code != status {
			t.Fatalf("GET %s status=%d body=%s", path, response.Code, response.Body)
		}
		var payload struct{ Data json.RawMessage }
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Data
	}
	get("a/record_summary", 200)
	get("a/monthly_trend?event=333&average=true", 200)
	for _, tc := range []struct {
		query string
		count int
		total int
		first int64
	}{
		{"", 100, 125, 1},
		{"&size=20&page=2", 20, 125, 21},
		{"&wca_id=+2020aaaa01+", 63, 63, 1},
		{"&wca_id=2020aaaa01&size=20&page=2", 20, 63, 41},
		{"&wca_id=2020XXXX01", 0, 0, 0},
	} {
		var page struct {
			Total int
			Items []types.DiyRankingHistoricRecord
		}
		if err := json.Unmarshal(get("a/record_history?event=333"+tc.query, 200), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total != tc.total || len(page.Items) != tc.count || (tc.count > 0 && page.Items[0].ID != tc.first) {
			t.Fatalf("history query=%s page=%+v", tc.query, page)
		}
	}
	get("a/podium_standings?event=333ft&medal=1", 200)
	if fixture.podiumQuery.Event != "333ft" || fixture.podiumQuery.Medal != 1 {
		t.Fatalf("podium query=%+v", fixture.podiumQuery)
	}
	get("a/podiums?event=magic&size=20&page=2&wca_id=2020AAAA01", 200)
	if fixture.podiumQuery.Size != 20 || fixture.podiumQuery.Page != 2 || fixture.podiumQuery.WcaID != ids[0] {
		t.Fatalf("award query=%+v", fixture.podiumQuery)
	}
	for _, path := range []string{
		"a/record_history", "a/record_history?event=invalid", "a/monthly_trend?event=333&average=broken",
		"a/podiums?event=invalid", "a/podiums?medal=4", "a/podium_standings?medal=-1",
	} {
		get(path, 400)
	}
	for _, endpoint := range []string{"record_summary", "record_history?event=333", "monthly_trend?event=333", "podiums", "podium_standings"} {
		get("missing/"+endpoint, 404)
	}
}
