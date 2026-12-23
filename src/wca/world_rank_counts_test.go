package wca

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"github.com/patrickmn/go-cache"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openRankDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&types.RanksSingle{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPersonWorldRankCounts(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}, &types.Result{}, &types.Competition{}, &types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	const id = "2020TEST01"
	for _, data := range []any{
		&types.Person{WcaID: id, Name: "Example", SubID: 1},
		&[]types.RanksSingle{
			{PersonID: id, EventID: "333", Best: 500, WorldRank: 1},
			{PersonID: "tie", EventID: "333", Best: 500, WorldRank: 1},
			{PersonID: "dnf", EventID: "333", Best: -1, WorldRank: 3},
			{PersonID: "unranked", EventID: "333", Best: 600},
			{PersonID: id, EventID: "222", Best: 200, WorldRank: 1},
		},
		&types.RanksAverage{PersonID: id, EventID: "333", Best: 700, WorldRank: 1},
	} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db, cache: cache.New(cache.NoExpiration, 0)}
	profile, err := w.GetPersonInfo(id)
	if err != nil {
		t.Fatal(err)
	}
	cube := profile.PersonalRecords["333"]
	if cube.Best.WorldBest != 500 || cube.Avg.WorldBest != 700 || cube.Best.WorldCount != 2 || cube.Avg.WorldCount != 1 || profile.PersonalRecords["222"].Best.WorldCount != 1 {
		t.Fatalf("unexpected ranks: %+v %+v", cube.Best, cube.Avg)
	}
	encoded, err := json.Marshal(profile)
	if err != nil || !strings.Contains(string(encoded), `"world_count":2`) || !strings.Contains(string(encoded), `"world_best":500`) {
		t.Fatalf("profile JSON: %s, %v", encoded, err)
	}
	encoded, err = json.Marshal(types.PersonResult{})
	if err != nil || strings.Contains(string(encoded), "world_count") || strings.Contains(string(encoded), "world_best") {
		t.Fatalf("unavailable count: %s, %v", encoded, err)
	}
}

func TestWorldRankCountsSnapshotAndRetry(t *testing.T) {
	var counts worldRankCountCache
	db := openRankDB(t)
	singles, averages := counts.forDB(db) // average table unavailable
	if singles == nil || averages != nil {
		t.Fatal("failed count must not invalidate the other metric")
	}
	if err := db.AutoMigrate(&types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&types.RanksSingle{EventID: "333", Best: 1, WorldRank: 1}).Error; err != nil {
		t.Fatal(err)
	}
	singles, averages = counts.forDB(db)
	if len(singles) != 0 || averages == nil {
		t.Fatal("expected cached singles and a retried average count")
	}
	replacement := openRankDB(t)
	if err := replacement.AutoMigrate(&types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	if err := replacement.Create(&types.RanksSingle{EventID: "222", Best: 1, WorldRank: 1}).Error; err != nil {
		t.Fatal(err)
	}
	singles, _ = counts.forDB(replacement)
	if singles["222"] != (rankStats{Total: 1, Best: 1}) {
		t.Fatal("stale snapshot")
	}
}

func TestWorldRankCountsConcurrentSnapshots(t *testing.T) {
	var counts worldRankCountCache
	var requests sync.WaitGroup
	for _, event := range []string{"333", "222"} {
		db := openRankDB(t)
		if err := db.AutoMigrate(&types.RanksAverage{}); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&types.RanksSingle{EventID: event, Best: 1, WorldRank: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&types.RanksAverage{EventID: event, Best: 2, WorldRank: 1}).Error; err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 8; i++ {
			requests.Add(1)
			go func(event string) {
				defer requests.Done()
				singles, averages := counts.forDB(db)
				if singles[event] != (rankStats{Total: 1, Best: 1}) || averages[event] != (rankStats{Total: 1, Best: 2}) {
					t.Errorf("mismatched snapshot for %s: %v, %v", event, singles, averages)
				}
			}(event)
		}
	}
	requests.Wait()
}
