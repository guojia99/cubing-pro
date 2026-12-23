package statistics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/convenient/job"
	"github.com/guojia99/cubing-pro/src/internel/database/model/system"
	"github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDiyRankingManagement(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&system.KeyValue{}, &user.User{}); err != nil {
		t.Fatal(err)
	}
	service := &svc.Svc{DB: db}
	router := gin.New()
	router.GET("/boards", GetDiyRankingMaps(service))
	router.POST("/boards", AddDiyRankingMap(service))
	router.GET("/boards/:key/persons", GetDiyRankingMapPersons(service))
	router.POST("/boards/:key", UpdateDiyRankingMapPersons(service))
	router.DELETE("/boards/:key", DeleteDiyRankingMap(service))

	send := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, r)
		return response
	}
	check := func(method, path, body string, status int) json.RawMessage {
		t.Helper()
		w := send(method, path, body)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d, body: %s", method, path, w.Code, status, w.Body)
		}
		var envelope struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}

	if got := check(http.MethodGet, "/boards", "", 200); !bytes.Equal(got, []byte("[]")) {
		t.Fatalf("empty board list: %s", got)
	}

	var concurrent sync.WaitGroup
	for _, key := range []string{"a", "b", "c", "d"} {
		concurrent.Go(func() {
			resp := send(http.MethodPost, "/boards", fmt.Sprintf(`{"key":%q,"description":%q}`, key, key))
			if resp.Code != 200 {
				t.Errorf("create %s: %d %s", key, resp.Code, resp.Body)
			}
		})
	}
	concurrent.Wait()
	var boards []system.KeyValue
	if err := json.Unmarshal(check(http.MethodGet, "/boards", "", 200), &boards); err != nil || len(boards) != 4 {
		t.Fatalf("concurrent creates: boards=%+v, err=%v", boards, err)
	}

	check(http.MethodPost, "/boards", `{"key":"a","description":"duplicate"}`, 409)
	check(http.MethodPost, "/boards/a", `{"persons":["not-an-id"]}`, 400)
	check(http.MethodPost, "/boards/a", `{}`, 400)
	check(http.MethodPost, "/boards/a", `{"persons":["2020aaaa01"," 2020AAAA01 ","2020BBBB01"],"description":"Updated"}`, 200)
	if got := check(http.MethodGet, "/boards/a/persons", "", 200); string(got) != `["2020AAAA01","2020BBBB01"]` {
		t.Fatalf("normalized roster = %s", got)
	}
	check(http.MethodPost, "/boards/a", `{"persons":[]}`, 200)
	if got := check(http.MethodGet, "/boards/a/persons", "", 200); string(got) != "[]" {
		t.Fatalf("cleared roster = %s", got)
	}

	// A registered automatic board reads account bindings without the legacy job.
	if err := db.Create(&user.User{Name: "Member", CubeID: "member", WcaID: "2020MMMM01"}).Error; err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, "/boards/"+job.DiyCubingProKey+"/persons", "", 404)
	keys, err := diyRankingKeys(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := system.SetKeyJSONValue(db, job.DiyRankingsKey, append(keys, job.DiyCubingProKey), ""); err != nil {
		t.Fatal(err)
	}
	if got := check(http.MethodGet, "/boards/"+job.DiyCubingProKey+"/persons", "", 200); string(got) != `["2020MMMM01"]` {
		t.Fatalf("site roster = %s", got)
	}
	check(http.MethodDelete, "/boards/"+job.DiyCubingProKey, "", 403)
	check(http.MethodDelete, "/boards/"+job.DiyRankingsKey, "", 403)

	cacheKey := job.DiyRankingsKey + "/a/data"
	if err := system.SetKeyJSONValue(db, cacheKey, map[string]any{"333": nil}, ""); err != nil {
		t.Fatal(err)
	}
	check(http.MethodDelete, "/boards/a", "", 200)
	check(http.MethodGet, "/boards/a/persons", "", 404)
	check(http.MethodPost, "/boards/a", `{"persons":["2020AAAA01"]}`, 404)
	var remaining int64
	if err := db.Unscoped().Model(&system.KeyValue{}).Where("id IN ?", []string{"a", cacheKey}).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("deleted rows = %d, err = %v", remaining, err)
	}
	check(http.MethodPost, "/boards", `{"key":"a","description":"Recreated"}`, 200)
	if got := check(http.MethodGet, "/boards/a/persons", "", 200); string(got) != "[]" {
		t.Fatalf("recreated roster = %s", got)
	}
}

type diyRankingRecordsFixture struct {
	wca.WCA
	withFTO bool
}

func (fixture diyRankingRecordsFixture) GetDiyRankingRecords(_ context.Context, ids, events []string) ([]types.DiyRankingPerson, error) {
	people := make([]types.DiyRankingPerson, len(ids))
	for i, id := range ids {
		people[i] = types.DiyRankingPerson{
			Person: types.Person{WcaID: id},
			Records: map[string]types.DiyRankingRecord{
				"333": {Single: 800 + i, Average: 1100 + i},
			},
		}
		if fixture.withFTO && slices.Contains(events, "fto") {
			people[i].Records["fto"] = types.DiyRankingRecord{Single: 2500 + i, Average: 3000 - i}
		}
	}
	return people, nil
}

func TestDiyRankingPlayerLookupAndPagination(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&system.KeyValue{}); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 105)
	for i := range ids {
		ids[i] = fmt.Sprintf("2020TES%c%02d", 'A'+i/99, i%99+1)
	}
	if err := system.SetKeyJSONValue(db, job.DiyRankingsKey, []string{"a"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := system.SetKeyJSONValue(db, "a", ids, "Fixture board"); err != nil {
		t.Fatal(err)
	}
	service := &svc.Svc{DB: db, Wca: diyRankingRecordsFixture{}}
	router := gin.New()
	router.POST("/boards/:key/kinch", DiyRankingsKinch(service))
	router.GET("/boards/:key/sor", DiyRankingSor(service))
	router.GET("/boards/:key/coverage", DiyRankingCoverage(service))
	check := func(method, path, body string, count, total, firstRank int) {
		t.Helper()
		r := httptest.NewRequest(method, "/boards/a"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, r)
		var payload struct {
			Data struct {
				Total int
				Items []struct{ Rank int }
			}
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || response.Code != 200 {
			t.Fatalf("%s %s: status=%d, body=%s, err=%v", method, path, response.Code, response.Body, err)
		}
		data := payload.Data
		if data.Total != total || len(data.Items) != count || (count > 0 && data.Items[0].Rank != firstRank) {
			t.Fatalf("%s %s: data=%+v, want %d items, total %d and first rank %d", method, path, data, count, total, firstRank)
		}
	}
	check(http.MethodPost, "/kinch", `{"events":["333"]}`, 100, 105, 1)
	check(http.MethodPost, "/kinch", `{"events":["333"],"page":3,"size":50}`, 5, 105, 101)
	id := strings.ToLower(ids[102])
	check(http.MethodPost, "/kinch", fmt.Sprintf(`{"events":["333"],"wca_id":%q}`, id), 1, 1, 103)
	check(http.MethodGet, "/sor?events=333&withSingle=true&wca_id="+id, "", 1, 1, 103)
	check(http.MethodGet, "/coverage?page=3&size=50", "", 5, 105, 1)
	check(http.MethodGet, "/coverage?wca_id="+id, "", 1, 1, 1)
}

func (diyRankingRecordsFixture) GetDiyRatingInputs(_ context.Context, ids []string) (map[string]*types.DiyRatingInput, error) {
	out := make(map[string]*types.DiyRatingInput, len(ids))
	for _, id := range ids {
		out[id] = &types.DiyRatingInput{CompetitionCount: 1}
	}
	return out, nil
}

func openDiyRatingRoster(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&system.KeyValue{}); err != nil {
		t.Fatal(err)
	}
	if err := system.SetKeyJSONValue(db, job.DiyRankingsKey, []string{"a"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := system.SetKeyJSONValue(db, "a", []string{"2020TEST01", "2020TEST02"}, ""); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDiyRankingsFTO(t *testing.T) {
	db := openDiyRatingRoster(t)
	for _, withFTO := range []bool{false, true} {
		router := gin.New()
		router.GET("/boards/:key", DiyRankings(&svc.Svc{DB: db, Wca: diyRankingRecordsFixture{withFTO: withFTO}}))
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/boards/a", nil))
		var result struct{ Data map[string][]job.WcaResult }
		if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil || resp.Code != http.StatusOK {
			t.Fatalf("unexpected board response: %s (%v)", resp.Body, err)
		}
		rows, present := result.Data["fto"]
		if present != withFTO || (withFTO && (len(rows) != 2 || rows[0].BestPersonWCAID != "2020TEST01" || rows[0].AvgPersonWCAID != "2020TEST02")) {
			t.Fatalf("with FTO = %t, unexpected FTO rankings: %+v", withFTO, rows)
		}
	}
}

func TestDiyRatingInputsRosterAndBatchLimit(t *testing.T) {
	db := openDiyRatingRoster(t)
	router := gin.New()
	router.POST("/boards/:key/rating_inputs", DiyRatingInputs(&svc.Svc{DB: db, Wca: diyRankingRecordsFixture{}}))
	check := func(body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/boards/a/rating_inputs", strings.NewReader(body)))
		if resp.Code != status {
			t.Fatalf("expected %d, got %d: %s", status, resp.Code, resp.Body)
		}
		return resp
	}
	check(`{"persons":[]}`, 400)
	check(`{"persons":[" "]}`, 400)
	check(`{"persons":["2020TEST01","2020TEST03"]}`, 400)
	check(`{"persons":[`+strings.Repeat(`"2020TEST01",`, 25)+`"2020TEST02"]}`, 400)
	resp := check(`{"persons":[" 2020test02 ","2020TEST02"]}`, 200)
	var result struct {
		Data map[string]types.DiyRatingInput
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil || len(result.Data) != 1 || result.Data["2020TEST02"].CompetitionCount != 1 {
		t.Fatalf("unexpected rating inputs: %s (%v)", resp.Body, err)
	}
}
