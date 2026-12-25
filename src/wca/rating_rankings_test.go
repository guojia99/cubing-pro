package wca

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca/rating"
	"gorm.io/driver/mysql"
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
		ratingPair:   ratingPair{"wca_20261223", "wca_rating_20261223_ratingv1_123"},
		Previous:     ratingPair{"wca_20261222", "wca_rating_20261222_ratingv1_122"},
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
		if err != nil || read.ratingPair != m.ratingPair || read.Status != status || read.PendingAsOf != m.PendingAsOf ||
			!read.protects(m.Previous.WCA) || !read.protects(m.Previous.Ratings) || read.protects("wca_20210101") {
			t.Fatal(read, err)
		}
	}
	// Warm readers retain the pair even if the manifest is temporarily damaged.
	w := &wca{dbPath: dir}
	w.ratings.current = &ratingGeneration{ratingPair: m.ratingPair}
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

func TestRatingRankingsMySQL(t *testing.T) {
	raw, target := ratingSource(t), testutil.OpenMySQL(t)
	var n int
	var events []string
	err := withRatingLock(raw, "rating_test_build", 0, func(conn *gorm.DB) error {
		var err error
		n, events, err = buildRatingSnapshot(conn, target, time.Now())
		return err
	})
	if err != nil || n != 4 || len(events) != 17 {
		t.Fatal(n, events, err)
	}
	g := &ratingGeneration{raw: raw, board: target}
	status := RatingStatus{Status: "failed", AsOf: "2026-12-24", PendingAsOf: "2026-12-25", AvailableEvents: events}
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
	if p.Total != 3 || len(p.Data) != 3 || p.Data[0].ID != "2000TEST01" || p.Data[1].Rank != 1 || p.Data[2].Rank != 3 || p.Status != "failed" {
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
	q.Events = []string{"444", "333", "222"}
	q.Search = ""
	p = get(q)
	if !slices.Equal(p.Events, events[:3]) || len(p.Data[0].Breakdown.Events) != 3 || p.Total != 2 || p.Data[0].Points != 18 || p.Data[1].Rank != 2 {
		t.Fatalf("custom: %+v", p)
	}
	q.Scope = "world"
	q.Country = ""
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
	q.Page = 1
	q.Events = events
	get(q)
	var count int
	target.Raw("SELECT COUNT(*) FROM rank_cache").Scan(&count)
	if count != 2 {
		t.Fatalf("custom cache slots %d", count)
	}
	for _, e := range events[2:11] {
		q.Events = []string{"333", "222", e}
		get(q)
	}
	target.Raw("SELECT COUNT(*) FROM rank_cache").Scan(&count)
	if count != ratingCacheSlots {
		t.Fatal(count)
	}
	target.Exec("UPDATE rank_cache SET touched=UTC_TIMESTAMP()-INTERVAL 25 HOUR")
	get(q)
	target.Raw("SELECT COUNT(*) FROM rank_cache").Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
}

func TestRatingRebuildRetryMySQL(t *testing.T) {
	source := ratingSource(t)
	dialect := source.Dialector.(*mysql.Dialector)
	prefix, _, found := strings.Cut(dialect.DSN, "/"+dialect.DSNConfig.DBName)
	if !found {
		t.Fatal("missing test database name")
	}
	s := syncer{DbPath: t.TempDir(), DbURL: prefix + "/"}
	// Use only the isolated source, a private manifest and the schemas created
	// by this test. Never run the server-wide retention job on a test server.
	build := func(conn *gorm.DB, old ratingManifest, day int, wantSuccess bool) ratingManifest {
		t.Helper()
		date := time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)
		s.currentDB = date.Format("wca_20060102")
		err := s.rebuildRatings(conn, old, date)
		if (err == nil) != wantSuccess {
			t.Fatalf("build success = %t, error %v", wantSuccess, err)
		}
		m, err := readRatings(s.DbPath)
		if err != nil {
			t.Fatal(err)
		}
		if wantSuccess && m.Ratings != old.Ratings {
			t.Cleanup(func() {
				if err := source.Exec("DROP DATABASE `" + m.Ratings + "`").Error; err != nil {
					t.Error(err)
				}
			})
		}
		return m
	}
	first := build(source, ratingManifest{}, 23, true)
	board, err := gorm.Open(mysql.Open(s.DbURL+first.Ratings+mysqlOtherSet), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer closeRatingDB(board)
	w := &wca{dbPath: s.DbPath}
	w.ratings.current = &ratingGeneration{ratingPair: first.ratingPair, raw: source, board: board}
	// The next export has no WCA tables yet. It must not replace the first one.
	failed := build(testutil.OpenMySQL(t), first, 24, false)
	if failed.Status != "failed" || failed.PendingAsOf != "2026-12-24" || failed.ratingPair != first.ratingPair {
		t.Fatalf("failed publication: %+v", failed)
	}
	q := RatingQuery{View: "overview", Scope: "world", Page: 1, Size: 24}
	page, err := w.GetRatingRankings(context.Background(), q)
	if err != nil || page.Total != 3 || page.Status != "failed" || page.AsOf != "2026-12-23" {
		t.Fatalf("fallback read: %+v %v", page, err)
	}
	if db, day := w.ratingDatabase(); db != source || day != first.WCA {
		t.Fatal("player data advanced ahead of the ratings")
	}
	next := build(source, failed, 24, true)
	if next.Status != "ready" || next.AsOf != "2026-12-24" || next.PendingAsOf != "" || next.Previous != first.ratingPair || next.Ratings == first.Ratings {
		t.Fatalf("retry: %+v", next)
	}
}
