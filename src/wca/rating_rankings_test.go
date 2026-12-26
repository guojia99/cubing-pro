package wca

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca/rating"
	"gorm.io/gorm"
)

func TestRatingQuery(t *testing.T) {
	base := RatingQuery{View: "overview", Scope: "world", Page: 1, Size: 24}
	for _, modify := range []func(*RatingQuery){
		func(q *RatingQuery) { q.View = "bad" },
		func(q *RatingQuery) { q.Page = 0 },
		func(q *RatingQuery) { q.Size = 51 },
		func(q *RatingQuery) { q.Scope = "country" },
		func(q *RatingQuery) { q.Country = "China" },
		func(q *RatingQuery) { q.Search = strings.Repeat("字", 33) },
		func(q *RatingQuery) { q.Events = rating.Events[:3] },
		func(q *RatingQuery) { q.View = "allEvents"; q.Events = []string{"333", "222"} },
		func(q *RatingQuery) { q.View = "allEvents"; q.Events = []string{"333", "222", "333"} },
		func(q *RatingQuery) { q.View = "allEvents"; q.Events = []string{"333", "222", "fto"} },
	} {
		q := base
		modify(&q)
		if !errors.Is(q.normalize(rating.Events[:17]), ErrRatingQuery) {
			t.Errorf("accepted %+v", q)
		}
	}
}

func TestRatingManifest(t *testing.T) {
	dir := t.TempDir()
	m, err := readRatings(dir)
	if err != nil || m.Status != "pending" {
		t.Fatal(m, err)
	}
	m = ratingManifest{
		WCA:          "wca_20261223",
		Previous:     "wca_20261222",
		RatingStatus: RatingStatus{Status: "ready", AsOf: "2026-12-23", AvailableEvents: rating.Events, ScoreVersion: rating.Version, RowCount: 3},
	}
	for _, status := range []string{"ready", "building", "failed"} {
		m.Status = status
		if status != "ready" {
			m.PendingAsOf = "2026-12-24"
		}
		if err := m.publish(dir); err != nil {
			t.Fatal(err)
		}
		read, err := readRatings(dir)
		if err != nil || read.WCA != m.WCA || read.Status != status || read.PendingAsOf != m.PendingAsOf ||
			!read.protects(m.Previous) || !read.protects(m.WCA) || read.protects("wca_20210101") {
			t.Fatal(read, err)
		}
	}
	// Warm readers retain the published WCA database even if the manifest is temporarily damaged.
	w := &wca{dbPath: dir}
	w.ratings.current = &ratingGeneration{WCA: m.WCA}
	if _, err := w.RatingStatus(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"{", "{}", `{"status":"ready"}`} {
		if err := os.WriteFile(filepath.Join(dir, ratingFile), []byte(invalid), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err = readRatings(dir); err == nil {
			t.Fatal("accepted partial manifest")
		}
		if status, g, err := w.readGeneration(); err != nil || status.Status != "failed" || status.AsOf != m.AsOf || g != w.ratings.current {
			t.Fatalf("lost last usable snapshot: %+v %v", status, err)
		}
	}
}

func ratingSource(t *testing.T) *gorm.DB {
	t.Helper()
	raw := testutil.OpenMySQL(t)
	for _, stmt := range []string{
		`CREATE TABLE persons(wca_id VARCHAR(10),sub_id INT,name VARCHAR(100),country_id VARCHAR(50))`,
		`INSERT INTO persons VALUES ('2000TEST01',1,'A','China'),('2000TEST02',1,'B','Canada'),('2000TEST03',1,'李_%','China'),('2000TEST04',1,'DNF','China'),('2000TEST01',2,'alias','China')`,
		`CREATE TABLE countries(id VARCHAR(50),iso2 CHAR(2))`, `INSERT INTO countries VALUES ('China','CN'),('Canada','CA')`,
		`CREATE TABLE ranks_single(person_id VARCHAR(10),event_id VARCHAR(10),best INT,world_rank INT,country_rank INT)`,
		`CREATE TABLE ranks_average LIKE ranks_single`,
		`INSERT INTO ranks_single VALUES ('2000TEST01','333',100,1,1),('2000TEST02','333',100,1,1),('2000TEST03','333',500,4,2),('2000TEST01','222',101,1,1),('2000TEST02','222',101,1,1)`,
		`CREATE TABLE competitions(id VARCHAR(32),year INT,month INT,day INT)`, `INSERT INTO competitions VALUES('Test',2026,12,24)`,
		`CREATE TABLE results(id INT,person_id VARCHAR(10),competition_id VARCHAR(32),event_id VARCHAR(10),round_type_id CHAR(1),pos INT,best INT,average INT,regional_single_record VARCHAR(10),regional_average_record VARCHAR(10))`,
		`INSERT INTO results VALUES(1,'2000TEST03','Test','333','f',8,500,0,'','')`,
		`CREATE TABLE result_attempts(result_id INT,value INT,attempt_number INT)`, `INSERT INTO result_attempts VALUES(1,500,2),(1,-1,1)`,
	} {
		if err := raw.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := raw.Exec("INSERT INTO persons VALUES (?,1,'restricted','China')", restrictedPlayerID).Error; err != nil {
		t.Fatal(err)
	}
	return raw
}

// Exercise the actual static task registry, with unrelated tasks already done.
func ratingSyncer(t *testing.T, dir, name string) *syncer {
	t.Helper()
	db := ratingSource(t)
	if err := db.AutoMigrate(&staticSyncDone{}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"setStaticPersonRankWithTimer", "setStaticSuccessRateResult", "setStaticAllEventAvg",
		"setStaticAllEventChampionshipsPodium", "setStaticRankWithPersonStartYear", "setStaticPersonPodium",
	} {
		if err := db.Create(&staticSyncDone{Key: key}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &syncer{db: db, DbPath: dir, currentDB: name}
}

func runRatingSync(t *testing.T, s *syncer, wantStatus string) ratingManifest {
	t.Helper()
	if err := s.syncStatics(); err != nil {
		t.Fatal(err)
	}
	m, err := readRatings(s.DbPath)
	if err != nil || m.Status != wantStatus {
		t.Fatalf("expected %s, got %+v, %v", wantStatus, m, err)
	}
	var done bool
	if err := s.db.Raw("SELECT EXISTS(SELECT 1 FROM static_sync_dones WHERE `key`=?)", ratingSyncKey).Scan(&done).Error; err != nil || done != (wantStatus == "ready") {
		t.Fatalf("unexpected completion key: %t, %v", done, err)
	}
	return m
}

func TestRatingRankingsMySQL(t *testing.T) {
	s := ratingSyncer(t, t.TempDir(), "wca_20261224")
	m := runRatingSync(t, s, "ready")
	events := m.AvailableEvents
	if m.RowCount != 4 || len(events) != 17 {
		t.Fatal(m)
	}
	g := &ratingGeneration{db: s.db, WCA: s.currentDB}
	status := m.RatingStatus
	get := func(q RatingQuery) *RatingPage {
		t.Helper()
		p, err := queryRatingRankings(context.Background(), g, status, q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	q := RatingQuery{View: "allEvents", Scope: "world", Page: 1, Size: 24}
	p := get(q)
	if p.Total != 3 || len(p.Data) != 3 || p.Data[0].ID != "2000TEST01" || p.Data[1].Rank != 1 || p.Data[2].Rank != 3 || p.Status != "ready" {
		t.Fatalf("incorrect ranks: %+v", p)
	}
	q.Search = "_%"
	p = get(q)
	if p.Total != 1 || p.Data[0].Rank != 3 {
		t.Fatal("search renumbered or matched wildcards")
	}
	points := p.Data[0].Points
	q.Scope = "country"
	q.Country = "CN"
	p = get(q)
	if p.Total != 1 || p.Data[0].Rank != 2 || p.Data[0].Points != points {
		t.Fatal("country scope changed global benchmark")
	}
	if g.custom != nil {
		t.Fatal("standard views loaded the custom score matrix")
	}
	q.Events = []string{"444", "333", "222"}
	q.Search = ""
	// An incomplete read must not poison future requests for this snapshot.
	bad := status
	bad.RowCount++
	if _, err := queryRatingRankings(context.Background(), g, bad, q); err == nil || g.custom != nil {
		t.Fatal("cached an incomplete score matrix")
	}
	p = get(q)
	if !slices.Equal(p.Events, events[:3]) || len(p.Data[0].Breakdown.Events) != 3 || p.Total != 2 || p.Data[0].Points != 18 || p.Data[1].Rank != 2 {
		t.Fatalf("custom: %+v", p)
	}
	q.Country = "China"
	q.Search = "2000test02"
	if p = get(q); p.Total != 0 || len(p.Data) != 0 {
		t.Fatal("exact search ignored country")
	}
	q.Scope = "world"
	q.Country = ""
	q.Search = "_%"
	if p = get(q); p.Total != 1 || p.Data[0].Rank != 3 {
		t.Fatal("custom search renumbered or matched wildcards")
	}
	q.Search = "test"
	if p = get(q); p.Total != 4 || p.Data[3].ID != "2000TEST04" || p.Data[3].Rank != 0 {
		t.Fatal("expected unranked players at end of custom search")
	}
	q.Search = "2000test04"
	p = get(q)
	if p.Total != 1 || p.Data[0].Rank != 0 {
		t.Fatal("unrated player missing")
	}
	q.Search = ""
	q.Size = 1
	q.Page = 2
	p = get(q)
	if p.Data[0].ID != "2000TEST02" || p.Data[0].Rank != 1 {
		t.Fatal("tie split across pages")
	}
	q.Page = 4
	q.Events = events[:3]
	if p = get(q); p.Total != 3 || len(p.Data) != 0 {
		t.Fatal("out-of-bounds page")
	}
	q.Page = 1
	q.Events = events
	if p = get(q); len(p.Data[0].Breakdown.Events) != len(rating.Events) || len(g.custom.recent) != 2 {
		t.Fatal("expected one cached ranking per scope, excluding the full ranking")
	}
	world, country := g.custom.recent[0], g.custom.recent[1]
	for _, e := range events[3:12] {
		q.Events = []string{"333", "222", e}
		get(q)
		q.Events = events[:3]
		get(q)
	}
	if recent := g.custom.recent; len(recent) != ratingCacheSlots || recent[0] != world || slices.Contains(recent, country) {
		t.Fatal("cache must reuse the most recent combinations and evict the oldest")
	}
}

func TestRatingCustomConcurrentMySQL(t *testing.T) {
	s := ratingSyncer(t, t.TempDir(), "wca_20261224")
	m := runRatingSync(t, s, "ready")
	g := &ratingGeneration{db: s.db, WCA: s.currentDB}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			q := RatingQuery{View: "allEvents", Scope: "world", Page: 1, Size: 24, Events: m.AvailableEvents[:3+i%4]}
			<-start
			p, err := queryRatingRankings(context.Background(), g, m.RatingStatus, q)
			if err != nil || len(p.Data) != 3 || p.Data[0].Points != 54/float64(len(q.Events)) || p.Data[2].Rank != 3 {
				t.Errorf("unexpected concurrent result for %v: %+v %v", q.Events, p, err)
			}
		})
	}
	close(start)
	wg.Wait()
	if g.custom == nil || len(g.custom.recent) != 4 {
		t.Fatal("concurrent requests did not share rankings")
	}
}

func TestRatingStaticSyncMySQL(t *testing.T) {
	s := ratingSyncer(t, t.TempDir(), "wca_20261224")
	// Upgrade an existing export which still has the old separate-database pointer.
	legacy := `{"status":"ready","wca_db":"wca_20261224","rating_db":"wca_rating_20261224_ratingv1_123","previous":{}}`
	if err := os.WriteFile(filepath.Join(s.DbPath, ratingFile), []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	if m, err := readRatings(s.DbPath); err != nil || m.Status != "pending" || m.WCA != "" {
		t.Fatal(m, err)
	}
	exec := func(stmt string) {
		t.Helper()
		if err := s.db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	// A second worker must not record success while the first holds the lock.
	if err := withRatingLock(s.db, "wca_rating_sync", 0, func(*gorm.DB) error {
		runRatingSync(t, s, "pending")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate a worker interrupted while creating staging tables.
	exec("CREATE TABLE static_rating_scores_new (id INT)")
	first := runRatingSync(t, s, "ready")
	if !s.ratingSyncComplete() || first.WCA != s.currentDB || first.ScoreVersion != rating.Version {
		t.Fatal(first)
	}
	if next := runRatingSync(t, s, "ready"); next.BuiltAt != first.BuiltAt {
		t.Fatal("same export rebuilt")
	}
	w := &wca{dbPath: s.DbPath, db: s.db, dbName: s.currentDB}
	q := RatingQuery{View: "allEvents", Events: []string{"333", "222", "444"}, Scope: "world", Page: 1, Size: 24}
	query := func(status, leader string) {
		t.Helper()
		p, err := w.GetRatingRankings(context.Background(), q)
		if err != nil || p.Status != status || p.Total != 3 || p.Data[0].ID != leader {
			t.Fatalf("unexpected custom ranking: %+v %v", p, err)
		}
	}
	query("ready", "2000TEST01")
	// A failed publication after RENAME must restore all the old tables.
	for _, table := range staticRatingTables {
		exec("CREATE TABLE " + table + "_new LIKE " + table)
	}
	if err := first.publishTables(s.db, filepath.Join(s.DbPath, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected publication to fail on the missing directory: %v", err)
	}
	// A cold reader must also be able to load the restored scores.
	w = &wca{dbPath: s.DbPath, db: s.db, dbName: s.currentDB}
	query("ready", "2000TEST01")
	// Fail after CREATE TABLE and continue serving the published scores.
	first.ScoreVersion = "older-algorithm"
	if err := first.publish(s.DbPath); err != nil {
		t.Fatal(err)
	}
	exec("RENAME TABLE result_attempts TO missing_attempts")
	failed := runRatingSync(t, s, "failed")
	if failed.WCA != first.WCA || failed.BuiltAt != first.BuiltAt || failed.PendingAsOf != first.AsOf {
		t.Fatal(failed)
	}
	query("failed", "2000TEST01")
	exec("RENAME TABLE missing_attempts TO result_attempts")
	exec("DELETE FROM ranks_single WHERE person_id='2000TEST01' AND event_id='222'")
	retry := runRatingSync(t, s, "ready")
	if retry.BuiltAt == first.BuiltAt || retry.ScoreVersion != rating.Version || retry.Previous != "" {
		t.Fatal(retry)
	}
	query("ready", "2000TEST02")
	// Rebuilding on the same day with the same scoring version also invalidates the cache.
	exec("INSERT INTO ranks_single VALUES ('2000TEST01','222',101,1,1)")
	exec("DROP TABLE static_rating_rank_group_total")
	if repaired := runRatingSync(t, s, "ready"); repaired.BuiltAt == retry.BuiltAt || !s.ratingSyncComplete() {
		t.Fatal("missing table not repaired")
	}
	query("ready", "2000TEST01")
	var n int
	if err := s.db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()
 AND table_name REGEXP '^static_rating_.*_(old|new)$'`).Scan(&n).Error; err != nil || n != 0 {
		t.Fatalf("unreleased build tables: %d %v", n, err)
	}
}

func TestRatingRebuildRetryMySQL(t *testing.T) {
	dir := t.TempDir()
	previous := ratingSyncer(t, dir, "wca_20261223")
	first := runRatingSync(t, previous, "ready")
	w := &wca{dbPath: dir, db: previous.db, dbName: first.WCA}
	current := ratingSyncer(t, dir, "wca_20261224")
	if err := current.db.Exec("RENAME TABLE ranks_single TO missing_ranks").Error; err != nil {
		t.Fatal(err)
	}
	failed := runRatingSync(t, current, "failed")
	if failed.PendingAsOf != "2026-12-24" || failed.WCA != first.WCA {
		t.Fatalf("failed publication: %+v", failed)
	}
	q := RatingQuery{View: "overview", Scope: "world", Page: 1, Size: 24}
	page, err := w.GetRatingRankings(context.Background(), q)
	if err != nil || page.Total != 3 || page.Status != "failed" || page.AsOf != "2026-12-23" {
		t.Fatalf("fallback read: %+v %v", page, err)
	}
	if db, day := w.ratingDatabase(); db != previous.db || day != first.WCA {
		t.Fatal("player data advanced ahead of the ratings")
	}
	if err := current.db.Exec("RENAME TABLE missing_ranks TO ranks_single").Error; err != nil {
		t.Fatal(err)
	}
	next := runRatingSync(t, current, "ready")
	if next.AsOf != "2026-12-24" || next.PendingAsOf != "" || next.Previous != first.WCA || next.WCA != current.currentDB {
		t.Fatalf("retry: %+v", next)
	}
	w.db, w.dbName = current.db, current.currentDB
	if db, day := w.ratingDatabase(); db != current.db || day != next.WCA {
		t.Fatal("ratings did not follow the new WCA database")
	}
}
