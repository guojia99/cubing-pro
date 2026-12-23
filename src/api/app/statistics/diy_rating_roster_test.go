package statistics

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/convenient/job"
	"github.com/guojia99/cubing-pro/src/internel/database/model/system"
	"github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

type ratingRosterFixture struct {
	wca.WCA
	calls int
	fail  bool
}

func (f *ratingRosterFixture) GetDiyRatingRoster(_ context.Context, ids []string) ([]types.DiyRatingMember, error) {
	f.calls++
	if f.fail {
		return nil, errors.New("unavailable")
	}
	rows := make([]types.DiyRatingMember, len(ids))
	for i, id := range ids {
		rows[i] = types.DiyRatingMember{Member: types.Person{WcaID: id, SubID: 1}, Input: &types.DiyRatingInput{CompetitionCount: i + 1}}
	}
	return rows, nil
}

func TestDiyRatingRosterHTTP(t *testing.T) {
	db := openDiyRatingRoster(t)
	set := func(key string, ids []string) {
		t.Helper()
		if err := system.SetKeyJSONValue(db, key, ids, ""); err != nil {
			t.Fatal(err)
		}
	}
	ids := make([]string, 58)
	for i := range ids {
		ids[i] = fmt.Sprintf("2020TEST%02d", i+1)
	}
	set("a", append(ids, " 2020test01 ", ""))
	client := &ratingRosterFixture{fail: true}
	router := gin.New()
	router.GET("/boards/:key/rating_inputs", DiyRatingRoster(&svc.Svc{DB: db, Wca: client}))
	get := func(tag, encoding string, status, calls int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/boards/a/rating_inputs?persons=2020FAKE99", nil)
		req.Header.Set("If-None-Match", tag)
		req.Header.Set("Accept-Encoding", encoding)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status || client.calls != calls {
			t.Fatalf("status=%d, WCA calls=%d, want %d and %d", res.Code, client.calls, status, calls)
		}
		return res
	}
	get("", "", 500, 1)
	client.fail = false
	first := get("", "", 200, 2)
	var payload struct{ Data []types.DiyRatingMember }
	if err := json.Unmarshal(first.Body.Bytes(), &payload); err != nil || len(payload.Data) != len(ids) {
		t.Fatalf("full roster length = %d, err = %v", len(payload.Data), err)
	}
	for i, row := range payload.Data {
		if row.Member.WcaID != ids[i] || row.Input == nil || row.Input.CompetitionCount != i+1 {
			t.Fatalf("row %d = %+v", i, row)
		}
	}
	tag := first.Header().Get("ETag")
	if tag == "" || first.Header().Get("Cache-Control") != "private, no-cache" || first.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("missing cache validators: %v", first.Header())
	}
	set("a", ids) // Same normalized roster, including the order.
	if hit := get("", "gzip;q=0", 200, 2); !bytes.Equal(first.Body.Bytes(), hit.Body.Bytes()) {
		t.Fatal("cached response changed")
	}
	compressed := get("", "br, gzip", 200, 2)
	if compressed.Header().Get("Content-Encoding") != "gzip" || compressed.Body.Len() >= first.Body.Len() || compressed.Header().Get("ETag") != tag {
		t.Fatal("expected a compressed response with the same validator")
	}
	reader, err := gzip.NewReader(compressed.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if plain, err := io.ReadAll(reader); err != nil || !bytes.Equal(first.Body.Bytes(), plain) {
		t.Fatalf("compressed response changed: %v", err)
	}
	if hit := get(tag, "gzip", 304, 2); hit.Body.Len() != 0 || hit.Header().Get("ETag") != tag {
		t.Fatal("unchanged roster should not be transferred again")
	}
	slices.Reverse(ids)
	set("a", ids)
	updated := get(tag, "", 200, 3)
	if updated.Header().Get("ETag") == tag || !bytes.Contains(updated.Body.Bytes(), []byte(`"wca_id":"2020TEST58"`)) {
		t.Fatal("roster order change did not invalidate cached data")
	}
	set("a", []string{})
	if empty := get(tag, "", 200, 4); !bytes.Contains(empty.Body.Bytes(), []byte(`"data":[]`)) {
		t.Fatal("an empty roster must return an empty list")
	}
	set(job.DiyRankingsKey, []string{})
	get("", "", 404, 4)
}

func TestDiyRatingRosterAccountBinding(t *testing.T) {
	db := openDiyRatingRoster(t)
	if err := db.AutoMigrate(&user.User{}); err != nil {
		t.Fatal(err)
	}
	if err := system.SetKeyJSONValue(db, job.DiyRankingsKey, []string{job.DiyCubingProKey}, ""); err != nil {
		t.Fatal(err)
	}
	client := &ratingRosterFixture{}
	router := gin.New()
	router.GET("/boards/:key/rating_inputs", DiyRatingRoster(&svc.Svc{DB: db, Wca: client}))
	check := func(calls int, want string) {
		t.Helper()
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/boards/"+job.DiyCubingProKey+"/rating_inputs", nil))
		if res.Code != 200 || client.calls != calls || !bytes.Contains(res.Body.Bytes(), []byte(want)) {
			t.Fatalf("calls = %d, status = %d, response = %s", client.calls, res.Code, res.Body)
		}
	}
	check(1, `"data":[]`)
	account := &user.User{Name: "Member", CubeID: "member", WcaID: "2020TEST01"}
	if err := db.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	check(2, `"wca_id":"2020TEST01"`)
	check(2, `"wca_id":"2020TEST01"`)
	if err := db.Model(account).Update("wca_id", "").Error; err != nil {
		t.Fatal(err)
	}
	check(3, `"data":[]`)
}

func TestDiyRatingRosterCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := ratingRosterCache{boards: make(map[string]*ratingRosterEntry)}
		db := &gorm.DB{}
		var calls atomic.Int32
		load := func() ([]byte, error) {
			calls.Add(1)
			time.Sleep(time.Second)
			return []byte("ok"), nil
		}
		get := func(board string) {
			entry, err := cache.get(context.Background(), board, db, []string{"A"}, load)
			if err != nil || string(entry.body) != "ok" {
				t.Errorf("load failed: %v", err)
			}
		}
		for range 10 {
			go get("a")
		}
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatalf("concurrent loads = %d", calls.Load())
		}
		time.Sleep(2 * time.Second)
		get("a")
		get("b")
		if calls.Load() != 2 {
			t.Fatal("expected independent caches by board")
		}
		db = &gorm.DB{}
		get("a")
		if calls.Load() != 3 {
			t.Fatal("new WCA export reused previous data")
		}
		time.Sleep(ratingRosterTTL + time.Second)
		get("a")
		if calls.Load() != 4 {
			t.Fatal("expired response was reused")
		}
	})
}

func TestDiyRatingRosterCanceledLeader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := ratingRosterCache{boards: make(map[string]*ratingRosterEntry)}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			_, err := cache.get(ctx, "a", nil, nil, func() ([]byte, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			})
			if !errors.Is(err, context.Canceled) {
				t.Errorf("leader error = %v", err)
			}
		}()
		synctest.Wait()
		go func() {
			entry, err := cache.get(context.Background(), "a", nil, nil, func() ([]byte, error) { return []byte("complete"), nil })
			if err != nil || string(entry.body) != "complete" {
				t.Errorf("waiter error = %v", err)
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
	})
}
