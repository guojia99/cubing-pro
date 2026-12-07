package job

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestFetchCubingChinaCompetitions(t *testing.T) {
	firstPage := make([]json.RawMessage, 100)
	for i := range firstPage {
		firstPage[i] = json.RawMessage(fmt.Sprintf(`{"alias":"Competition-%d"}`, i))
	}
	firstPage[0] = json.RawMessage(`{
		"id": 1633,
		"alias": "Wuhu-New-Year-2027",
		"wcaCompetitionId": "WuhuNewYearOpen2027",
		"name": "Wuhu New Year Open 2027",
		"nameZh": "2027WCA芜湖新年魔方赛",
		"locations": [
			{"index": 1, "provinceName": "安徽", "cityName": "合肥", "venueZh": "合肥场馆"},
			{"index": 0, "provinceName": "安徽", "cityName": "芜湖", "venueZh": "芜湖场馆"}
		]
	}`)
	pages := map[int][]json.RawMessage{
		0:   firstPage,
		100: {json.RawMessage(`{"alias":"Wenzhou-Open-2020","wcaCompetitionId":"","name":"Wenzhou Open 2020"}`)},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/competitions" || query.Get("status") != "announced" ||
			query.Get("type") != "WCA" || query.Get("take") != "100" || r.Header.Get("Accept-Language") != "zh-CN" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		skip, err := strconv.Atoi(query.Get("skip"))
		data, ok := pages[skip]
		if err != nil || !ok {
			t.Errorf("unexpected skip: %q", query.Get("skip"))
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"data": data, "total": 101, "skip": skip, "take": 100}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	competitions, err := fetchCubingChinaCompetitions(server.Client(), server.URL+"/competitions")
	if err != nil {
		t.Fatal(err)
	}
	if len(competitions) != 101 {
		t.Fatalf("got %d competitions, want 101", len(competitions))
	}
	wantFirst := CubingCompetition{
		ID:      "Wuhu-New-Year-2027",
		WcaID:   "WuhuNewYearOpen2027",
		Name:    "2027WCA芜湖新年魔方赛",
		EnName:  "Wuhu New Year Open 2027",
		City:    "安徽芜湖",
		Address: "芜湖场馆",
	}
	if competitions[0] != wantFirst {
		t.Errorf("first competition = %+v, want %+v", competitions[0], wantFirst)
	}
	wantLast := CubingCompetition{
		ID:     "Wenzhou-Open-2020",
		WcaID:  "WenzhouOpen2020",
		Name:   "Wenzhou Open 2020",
		EnName: "Wenzhou Open 2020",
	}
	if competitions[100] != wantLast {
		t.Errorf("last competition = %+v, want %+v", competitions[100], wantLast)
	}
}

func TestFetchCubingChinaCompetitionsIncompletePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[],"total":1,"skip":0,"take":100}`))
	}))
	defer server.Close()

	competitions, err := fetchCubingChinaCompetitions(server.Client(), server.URL)
	if competitions != nil || err == nil || !strings.Contains(err.Error(), "incomplete cubing competitions page") {
		t.Fatalf("got competitions=%v and error=%v, want an incomplete page error", competitions, err)
	}
}
