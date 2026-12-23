package wca

import (
	"context"
	"encoding/json"
	"maps"
	"strconv"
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
		&types.RanksSingle{PersonID: id, EventID: "333bf", Best: 4000, WorldRank: 1},
		&types.RanksAverage{PersonID: id, EventID: "333bf", Best: 4900, WorldRank: 1},
		&[]types.Result{
			{PersonID: "dnf", EventID: "333bf", Best: -1},
			{PersonID: "dnf", EventID: "333bf", Best: -1},
			{PersonID: id, EventID: "333bf", Best: -1},
			{PersonID: id, EventID: "333bf", Best: 4000},
			{PersonID: "dns", EventID: "333bf", Best: -2},
			{PersonID: "empty", EventID: "333bf"},
			{EventID: "333bf", Best: -1},
			{PersonID: "other", EventID: "333", Best: 500},
		},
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
	blind := profile.PersonalRecords["333bf"]
	if blind.Best.WorldParticipants != 2 || blind.Avg.WorldParticipants != 2 || blind.Avg.WorldCount != 1 || cube.Best.WorldParticipants != 0 {
		t.Fatalf("unexpected attempt populations: %+v %+v", blind.Best, blind.Avg)
	}
	encoded, err := json.Marshal(profile)
	if err != nil || !strings.Contains(string(encoded), `"world_count":2`) || !strings.Contains(string(encoded), `"world_best":500`) || !strings.Contains(string(encoded), `"world_participants":2`) {
		t.Fatalf("profile JSON: %s, %v", encoded, err)
	}
	encoded, err = json.Marshal(types.PersonResult{})
	if err != nil || strings.Contains(string(encoded), "world_top_times") || strings.Contains(string(encoded), "world_count") || strings.Contains(string(encoded), "world_best") || strings.Contains(string(encoded), "world_participants") {
		t.Fatalf("unavailable count: %s, %v", encoded, err)
	}
}

func TestWorldRankSpeedCutoffs(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}, &types.Result{}, &types.Competition{}, &types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	const id = "2020TEST01"
	if err := db.Create(&types.Person{WcaID: id, Name: "Example", SubID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	var singles []types.RanksSingle
	for i := 1; i <= 5000; i++ {
		rank, person := i, strconv.Itoa(i)
		if i == 10 {
			rank, person = 9, id // Two players tied for 9th, no 10th rank.
		}
		if i == 25 {
			rank = 24 // The top-25 grade also includes ties across the cutoff.
		}
		singles = append(singles, types.RanksSingle{EventID: "333", PersonID: person, Best: 300 + rank, WorldRank: rank})
	}
	if err := db.CreateInBatches(singles, 100).Error; err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO ranks_average SELECT person_id, '333', best + 100, world_rank, 0, 0 FROM ranks_single`,
		`INSERT INTO ranks_single SELECT person_id, '333bf', best, world_rank, 0, 0 FROM ranks_single WHERE event_id = '333'`,
		`INSERT INTO ranks_single SELECT person_id, 'fto', best, world_rank, 0, 0 FROM ranks_single WHERE event_id = '333' AND world_rank < 5000`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db, cache: cache.New(cache.NoExpiration, 0)}
	profile, err := w.GetPersonInfo(id)
	if err != nil {
		t.Fatal(err)
	}
	people, err := w.GetDiyRatingInputs(context.Background(), []string{id})
	if err != nil {
		t.Fatal(err)
	}
	cube := profile.PersonalRecords["333"]
	for metric, record := range map[string]*types.PersonResult{"single": cube.Best, "average": cube.Avg} {
		base := 300
		if metric == "average" {
			base = 400
		}
		want := types.WorldTopTimes{Top3: base + 3, Top10: base + 9, Top25: base + 24, Top50: base + 50, Top200: base + 200, Top1000: base + 1000}
		target := profile.RatingTargets.Events["333"][metric]
		if target.WorldBest != base+1 || target.WorldTopTimes == nil || *target.WorldTopTimes != want {
			t.Fatalf("%s shared cutoffs = %+v, want %+v", metric, target, want)
		}
		diy := people[id].Records["333"][metric].WorldTopTimes
		if record.WorldTopTimes == nil || *record.WorldTopTimes != want || diy == nil || *diy != want {
			t.Fatalf("%s profile=%+v diy=%+v want=%+v", metric, record.WorldTopTimes, diy, want)
		}
	}
	if profile.PersonalRecords["333bf"].Best.WorldTopTimes != nil || people[id].Records["fto"]["single"].WorldTopTimes != nil {
		t.Fatal("blind events and short leaderboards should not provide speed cutoffs")
	}
	encoded, err := json.Marshal(cube.Best)
	if err != nil || !strings.Contains(string(encoded), `"world_top_times":{"top3":303,"top10":309,"top25":324,"top50":350,"top200":500,"top1000":1300}`) {
		t.Fatalf("missing speed benchmarks in JSON: %s, %v", encoded, err)
	}
}

func TestWorldRankCountsSnapshotAndRetry(t *testing.T) {
	var counts worldRankCountCache
	db := openRankDB(t)
	singles, averages, _, _ := counts.forDB(db) // average table unavailable
	if singles == nil || averages != nil {
		t.Fatal("failed count must not invalidate the other metric")
	}
	if err := db.AutoMigrate(&types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&types.RanksSingle{EventID: "333", Best: 1, WorldRank: 1}).Error; err != nil {
		t.Fatal(err)
	}
	singles, averages, _, _ = counts.forDB(db)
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
	singles, _, _, _ = counts.forDB(replacement)
	if singles["222"] != (rankStats{Total: 1, Best: 1}) {
		t.Fatal("stale snapshot")
	}
}

func TestBlindPopulationSnapshotAndRetry(t *testing.T) {
	var counts worldRankCountCache
	makeDB := func() *gorm.DB {
		db := openRankDB(t)
		if err := db.AutoMigrate(&types.RanksAverage{}); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&types.RanksSingle{EventID: "333mbf", Best: 790360000, WorldRank: 1}).Error; err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := makeDB()
	singles, _, missing, missingTargets := counts.forDB(db)
	if missingTargets != nil || missing != nil || singles["333mbf"].Total != 1 {
		t.Fatal("missing results must not drop the rank table")
	}
	if err := db.AutoMigrate(&types.Result{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&types.Result{PersonID: "solver", EventID: "333mbf", Best: 790360000}).Error; err != nil {
		t.Fatal(err)
	}
	_, _, first, firstTargets := counts.forDB(db)
	if err := db.Create(&types.Result{PersonID: "other", EventID: "333mbf", Best: -1}).Error; err != nil {
		t.Fatal(err)
	}
	_, _, cached, _ := counts.forDB(db)
	replacement := makeDB()
	if err := replacement.AutoMigrate(&types.Result{}); err != nil {
		t.Fatal(err)
	}
	_, _, fresh, freshTargets := counts.forDB(replacement)
	if firstTargets["333mbf"]["single"].ByPoints[28] != 790360000 || len(firstTargets["333mbf"]) != 1 || len(freshTargets) != 0 {
		t.Fatalf("unexpected targets after retry and replacement: %v %v", firstTargets, freshTargets)
	}
	if first["333mbf"] != 1 || cached["333mbf"] != 1 || fresh == nil || len(fresh) != 0 {
		t.Fatalf("unexpected populations after retry and replacement: %v %v %v", first, cached, fresh)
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
				singles, averages, _, _ := counts.forDB(db)
				if singles[event] != (rankStats{Total: 1, Best: 1}) || averages[event] != (rankStats{Total: 1, Best: 2}) {
					t.Errorf("mismatched snapshot for %s: %v, %v", event, singles, averages)
				}
			}(event)
		}
	}
	requests.Wait()
}

func TestWorldRankSpecialTargetsWithoutPersonalRecords(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}, &types.Result{}, &types.Competition{}, &types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	const id = "2020TEST01"
	for _, data := range []any{
		&types.Person{WcaID: id, Name: "Newcomer", SubID: 1},
		&[]types.RanksSingle{
			{PersonID: "a", EventID: "333bf", Best: 1000, WorldRank: 1},
			{PersonID: "b", EventID: "333bf", Best: 1200, WorldRank: 2},
			{PersonID: "c", EventID: "333bf", Best: 1200, WorldRank: 2},
			{PersonID: "d", EventID: "333bf", Best: 2000, WorldRank: 4},
			{PersonID: "e", EventID: "333bf", Best: 2010, WorldRank: 5},
			{PersonID: "f", EventID: "333bf", Best: -1, WorldRank: 6},
			{PersonID: "a", EventID: "333fm", Best: 15, WorldRank: 1},
			{PersonID: "b", EventID: "333fm", Best: 16, WorldRank: 2},
			{PersonID: "c", EventID: "333fm", Best: 16, WorldRank: 2},
			{PersonID: "d", EventID: "333fm", Best: 17, WorldRank: 4},
		},
		&[]types.RanksAverage{
			{PersonID: "a", EventID: "333bf", Best: 1700, WorldRank: 1},
			{PersonID: "b", EventID: "333fm", Best: 1967, WorldRank: 1},
		},
	} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, person := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		if err := db.Create(&types.Result{EventID: "333bf", PersonID: person, Best: -1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db, dbName: "wca_20261223", cache: cache.New(cache.NoExpiration, 0)}
	profile, err := w.GetPersonInfo(id)
	if err != nil {
		t.Fatal(err)
	}
	if profile.RatingTargets == nil || profile.RatingTargets.AsOf != "2026-12-23" {
		t.Fatalf("missing export date: %+v", profile.RatingTargets)
	}
	targets := profile.RatingTargets.Events
	if len(profile.PersonalRecords) != 0 || !maps.Equal(targets["333bf"]["single"].ByPoints, map[int]int{27: 1200, 18: 2000, 13: 2010}) ||
		!maps.Equal(targets["333bf"]["average"].ByPoints, map[int]int{28: 1700}) ||
		!maps.Equal(targets["333fm"]["single"].ByPoints, map[int]int{27: 16}) ||
		!maps.Equal(targets["333fm"]["average"].ByPoints, map[int]int{28: 1967}) {
		t.Fatalf("unexpected event targets: %+v", targets)
	}
	encoded, err := json.Marshal(profile)
	if err != nil || !strings.Contains(string(encoded), `"rating_targets"`) || !strings.Contains(string(encoded), `"by_points":{"28":1700}`) {
		t.Fatalf("expected targets in profile JSON: %s, %v", encoded, err)
	}
}

func TestBlindGradeBoundaries(t *testing.T) {
	// Adjacent ranks in the 2026-12-23 export straddle the S threshold.
	stats := rankStats{Best: 1156, Total: 12523}
	if blindGrade("333bf", false, 1959, 157, stats, 20766) != 20 || blindGrade("333bf", false, 1960, 158, stats, 20766) != 19 {
		t.Fatal("unexpected blindfolded single threshold")
	}
	if blindGrade("333mbf", false, 680354800, 66, rankStats{Best: 380350302, Total: 4391}, 6976) != 20 {
		t.Fatal("multi-blind must compare net cubes plus unused time")
	}
}

func TestWorldRankCacheRetainsDatabaseForSameExport(t *testing.T) {
	active, duplicate := openRankDB(t), openRankDB(t)
	w := &wca{db: active, dbName: "wca_20261223"}
	w.useDatabase(duplicate, w.dbName)
	w.useDatabase(active, w.dbName)
	if w.currentDB() != active {
		t.Fatal("an unchanged export must retain its database handle and rank cache")
	}
	for db, wantOpen := range map[*gorm.DB]bool{active: true, duplicate: false} {
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		if err := sqlDB.Ping(); (err == nil) != wantOpen {
			t.Fatalf("expected open=%v, ping returned %v", wantOpen, err)
		}
	}
}
