package wca

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"github.com/patrickmn/go-cache"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
)

func TestDiyRankingHistoryQueries(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Result{}, &types.Competition{}, &types.RoundType{}); err != nil {
		t.Fatal(err)
	}
	const a, b, c, outside = "2020AAAA01", "2020BBBB01", "2020CCCC01", "2020XXXX01"
	for _, data := range []any{
		&[]types.Person{{WcaID: a, SubID: 1, Name: "A current"}, {WcaID: a, SubID: 2, Name: "A old"}, {WcaID: b, SubID: 1, Name: "B"}},
		&[]types.Competition{
			{ID: "Early", Name: "Early Open", Year: 2020, Month: 1, Day: 1, EndYear: 2020, EndMonth: 1, EndDay: 3},
			{ID: "Later", Name: "Later Open", Year: 2020, Month: 2, Day: 1},
			{ID: "Again", Name: "Again Open", Year: 2020, Month: 3, Day: 1},
		},
		&[]types.RoundType{
			{ID: "d", Rank: 20}, {ID: "b", Rank: 80},
			{ID: "c", Rank: 90, Final: true}, {ID: "f", Rank: 99, Final: true},
		},
		&[]types.Result{
			{ID: 1, PersonID: a, EventID: "333", CompetitionID: "Again", RoundTypeID: "f", Pos: 4, Best: 800, Average: 1200},
			{ID: 2, PersonID: a, EventID: "333", CompetitionID: "Early", RoundTypeID: "d", Pos: 1, Best: 1000, Average: 1400},
			{ID: 3, PersonID: b, EventID: "333", CompetitionID: "Early", RoundTypeID: "d", Pos: 2, Best: 1000, Average: 1300},
			{ID: 4, PersonID: outside, EventID: "333", CompetitionID: "Early", RoundTypeID: "f", Pos: 1, Best: 100, Average: 100},
			{ID: 5, PersonID: a, EventID: "333", CompetitionID: "Early", RoundTypeID: "f", Pos: 1, Best: 900, Average: 1200},
			{ID: 6, PersonID: b, EventID: "333", CompetitionID: "Early", RoundTypeID: "f", Pos: 2, Best: 950, Average: 1150},
			{ID: 7, PersonID: c, EventID: "333", CompetitionID: "Early", RoundTypeID: "f", Pos: 3, Best: -1, Average: -1},
			{ID: 20, PersonID: a, EventID: "333", CompetitionID: "Later", RoundTypeID: "c", Pos: 3, Best: 800, Average: 1100},
			{ID: 21, PersonID: b, EventID: "333", CompetitionID: "Later", RoundTypeID: "c", Pos: 1, Best: 800, Average: 1000},
			{ID: 22, PersonID: c, PersonName: "C historical", EventID: "333", CompetitionID: "Later", RoundTypeID: "c", Pos: 2, Best: 850, Average: 1200},
			{ID: 23, PersonID: b, EventID: "333", CompetitionID: "Again", RoundTypeID: "f", Pos: 1, Best: 850, Average: 1100},
			{ID: 24, PersonID: c, PersonName: "C historical", EventID: "333", CompetitionID: "Again", RoundTypeID: "f", Pos: 2, Best: 900, Average: 1050},
			{ID: 25, PersonID: c, EventID: "222", CompetitionID: "Early", RoundTypeID: "b", Pos: 1, Best: 100},
			{ID: 26, PersonID: b, EventID: "222", CompetitionID: "Early", RoundTypeID: "d", Pos: 1, Best: 50},
			{ID: 27, PersonID: c, PersonName: "C historical", EventID: "222", CompetitionID: "Early", RoundTypeID: "f", Pos: 1, Best: 300},
			{ID: 28, PersonID: a, EventID: "magic", CompetitionID: "Early", RoundTypeID: "f", Pos: 1, Best: 100},
			{ID: 29, PersonID: a, EventID: "333mbf", CompetitionID: "Early", RoundTypeID: "f", Best: 800200004, Average: 1},
			{ID: 30, PersonID: b, EventID: "333mbf", CompetitionID: "Early", RoundTypeID: "f", Best: 800200003},
		},
	} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db}
	ctx, ids := context.Background(), []string{a, b, c}

	t.Run("current record coholders and first attainment", func(t *testing.T) {
		rows, err := w.GetDiyRankingRecordSummary(ctx, ids)
		if err != nil || len(rows) != len(wcaEventsList) {
			t.Fatalf("summary = %+v, err = %v", rows, err)
		}
		index := slices.IndexFunc(rows, func(row types.DiyRankingRecordSummary) bool { return row.EventID == "333" })
		record := rows[index]
		if len(record.Single) != 2 || len(record.Average) != 1 || record.Single[0].ID != 20 ||
			record.Single[0].Name != "A current" || record.Single[0].CompetitionDate != "2020-02-01" ||
			record.Single[0].CompetitionName != "Later Open" || record.Single[1].WcaID != b || record.Average[0].Score != 1000 {
			t.Fatalf("333 summary = %+v", record)
		}
		mbf := rows[slices.IndexFunc(rows, func(row types.DiyRankingRecordSummary) bool { return row.EventID == "333mbf" })]
		if len(mbf.Single) != 1 || mbf.Single[0].WcaID != b || len(mbf.Average) != 0 {
			t.Fatalf("multi-blind summary = %+v", mbf)
		}
	})

	t.Run("chronological progression by event and metric", func(t *testing.T) {
		for _, average := range []bool{false, true} {
			rows, err := w.GetDiyRankingRecordHistory(ctx, ids, "333", average)
			want := []int64{20, 21, 5, 2, 3}
			if average {
				want = []int64{21, 6, 3}
			}
			if err != nil || len(rows) != len(want) {
				t.Fatalf("average=%v history=%+v, err=%v", average, rows, err)
			}
			for i, row := range rows {
				if row.ID != want[i] || (row.CompetitionID == "Early" && row.CompetitionDate != "2020-01-03") {
					t.Fatalf("average=%v row %d = %+v", average, i, row)
				}
			}
		}
		rows, err := w.GetDiyRankingRecordHistory(ctx, ids, "333mbf", true)
		if err != nil || len(rows) != 0 {
			t.Fatalf("multi-blind average=%+v, err=%v", rows, err)
		}
	})

	t.Run("final podium standings and medal-specific ties", func(t *testing.T) {
		for _, tc := range []struct {
			query types.DiyRankingPodiumQuery
			ids   []string
			ranks []int
		}{
			{types.DiyRankingPodiumQuery{}, []string{b, a, c}, []int{1, 2, 2}},
			{types.DiyRankingPodiumQuery{Medal: 1}, []string{a, b, c}, []int{1, 1, 3}},
			{types.DiyRankingPodiumQuery{Medal: 2}, []string{c, b}, []int{1, 2}},
			{types.DiyRankingPodiumQuery{Medal: 3}, []string{a}, []int{1}},
			{types.DiyRankingPodiumQuery{Event: "magic"}, []string{a}, []int{1}},
		} {
			rows, err := w.GetDiyRankingPodiumStandings(ctx, ids, tc.query)
			if err != nil || len(rows) != len(tc.ids) {
				t.Fatalf("query=%+v standings=%+v, err=%v", tc.query, rows, err)
			}
			for i, row := range rows {
				if row.WcaID != tc.ids[i] || row.Rank != tc.ranks[i] || row.Points != 3*row.Gold+2*row.Silver+row.Bronze {
					t.Fatalf("query=%+v row=%+v", tc.query, row)
				}
			}
			if tc.query == (types.DiyRankingPodiumQuery{}) && (rows[0].Points != 8 || rows[1].Points != 7 || rows[2].Points != 7 || rows[2].Name != "C historical") {
				t.Fatalf("overall standings=%+v", rows)
			}
		}
	})

	t.Run("all personal awards survive lookup and pagination", func(t *testing.T) {
		query := types.DiyRankingPodiumQuery{WcaID: " 2020aaaa01 ", Size: 1}
		rows, total, err := w.GetDiyRankingPodiumResults(ctx, ids, query)
		if err != nil || total != 3 || len(rows) != 1 || rows[0].ID != 20 || rows[0].CompetitionDate != "2020-02-01" {
			t.Fatalf("personal awards=%+v total=%d err=%v", rows, total, err)
		}
		query.Page = 2
		rows, total, err = w.GetDiyRankingPodiumResults(ctx, ids, query)
		if err != nil || total != 3 || len(rows) != 1 || rows[0].ID != 5 {
			t.Fatalf("second award=%+v total=%d err=%v", rows, total, err)
		}
		query.Page = 1000
		rows, total, err = w.GetDiyRankingPodiumResults(ctx, ids, query)
		if err != nil || total != 3 || len(rows) != 0 {
			t.Fatalf("oversized page=%+v total=%d err=%v", rows, total, err)
		}
		rows, total, err = w.GetDiyRankingPodiumResults(ctx, ids, types.DiyRankingPodiumQuery{Medal: 1, Event: "333"})
		if err != nil || total != 3 || len(rows) != 3 {
			t.Fatalf("gold awards=%+v total=%d err=%v", rows, total, err)
		}
		rows, total, err = w.GetDiyRankingPodiumResults(ctx, ids, types.DiyRankingPodiumQuery{WcaID: outside})
		if err != nil || total != 0 || len(rows) != 0 {
			t.Fatalf("outside awards=%+v total=%d err=%v", rows, total, err)
		}
	})
}

func TestDiyRankingMonthlySnapshots(t *testing.T) {
	db := testutil.OpenMySQL(t)
	// The monthly query must work directly from the snapshot table without a results table.
	if err := db.AutoMigrate(&types.StaticWithTimerRank{}); err != nil {
		t.Fatal(err)
	}
	const a, b, outside = "2020AAAA01", "2020BBBB01", "2020XXXX01"
	rows := []types.StaticWithTimerRank{
		{WcaID: a, EventID: "333", Year: 2020, Month: 1, Single: 900, Average: 1300},
		{WcaID: b, EventID: "333", Year: 2020, Month: 1, Single: 1001, Average: -1},
		{WcaID: a, EventID: "333", Year: 2020, Month: 2, Week: 1, Single: 800, Average: 1100},
		{WcaID: a, EventID: "333", Year: 2020, Month: 2, Week: 2, Single: 750, Average: 1000},
		{WcaID: b, EventID: "333", Year: 2020, Month: 2, Single: 900, Average: 1200},
		{WcaID: outside, EventID: "333", Year: 2020, Month: 2, Single: 100, Average: 100},
		{WcaID: a, EventID: "222", Year: 2020, Month: 2, Single: 200},
		{WcaID: a, EventID: "333", Year: 2020, Month: 3, Week: 1, Single: 700, Average: 900},
		{WcaID: a, EventID: "333", Year: 2020, Month: 3, Week: 2, Single: -1},
		{WcaID: b, EventID: "333", Year: 2020, Month: 3, Single: 0},
		{WcaID: a, EventID: "333mbf", Year: 2020, Month: 1, Single: 800200004},
		{WcaID: b, EventID: "333mbf", Year: 2020, Month: 1, Single: 790100002},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	w := &wca{db: db}
	for _, tc := range []struct {
		event   string
		average bool
		means   []float64
		counts  []int
	}{
		{"333", false, []float64{950.5, 825}, []int{2, 2}},
		{"333", true, []float64{1300, 1100}, []int{1, 2}},
		{"222", false, []float64{200}, []int{1}},
		{"333mbf", false, []float64{19.5}, []int{2}},
		{"333mbf", true, nil, nil},
	} {
		points, err := w.GetDiyRankingMonthlyTrend(context.Background(), []string{a, b, strings.ToLower(a)}, tc.event, tc.average)
		if err != nil || len(points) != len(tc.means) {
			t.Fatalf("event=%s average=%v points=%+v err=%v", tc.event, tc.average, points, err)
		}
		for i, point := range points {
			if math.Abs(point.Mean-tc.means[i]) > 0.00001 || point.Count != tc.counts[i] || point.Year != 2020 {
				t.Fatalf("event=%s average=%v point=%+v", tc.event, tc.average, point)
			}
		}
	}
	points, err := w.GetDiyRankingMonthlyTrend(context.Background(), nil, "333", true)
	if err != nil || points == nil || len(points) != 0 {
		t.Fatalf("empty roster points=%+v err=%v", points, err)
	}
}

func TestDiyRankingMonthlyIndex(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := ensureDiyRankingMonthlyIndex(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&types.StaticWithTimerRank{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE INDEX idx_wca_id ON static_with_timer_ranks (wca_id)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]types.StaticWithTimerRank{
		{WcaID: "2020AAAA01", EventID: "333", Year: 2020, Month: 1, Average: 1000},
		{WcaID: "2020BBBB01", EventID: "333", Year: 2020, Month: 1, Average: 2000},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var query string
	var args []any
	if err := db.Callback().Row().After("gorm:row").Register("test:monthly_index", func(tx *gorm.DB) {
		if sql := tx.Statement.SQL.String(); strings.HasPrefix(sql, "SELECT ") && strings.Contains(sql, "snapshot_order") {
			query = sql
			args = slices.Clone(tx.Statement.Vars)
		}
	}); err != nil {
		t.Fatal(err)
	}
	w := &wca{db: db}
	if _, err := w.GetDiyRankingMonthlyTrend(context.Background(), []string{"2020AAAA01", "2020BBBB01"}, "333", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "FORCE INDEX (idx_wca_id)") {
		t.Fatalf("legacy query=%s", query)
	}

	var creates atomic.Int64
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	if err := db.Callback().Raw().Before("gorm:raw").Register("test:monthly_index_creation", func(tx *gorm.DB) {
		if strings.HasPrefix(tx.Statement.SQL.String(), "CREATE INDEX "+diyRankingMonthlySnapshotIndex) {
			if creates.Add(1) == 1 {
				close(started)
				<-release
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	creator := make(chan error, 1)
	go func() { creator <- ensureDiyRankingMonthlyIndex(db) }()
	select {
	case <-started:
	case err := <-creator:
		t.Fatalf("index creation returned before DDL started: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("index creation did not start")
	}
	otherProcess := make(chan error, 1)
	go func() { otherProcess <- ensureDiyRankingMonthlyIndex(db) }()
	select {
	case err := <-otherProcess:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("another connection must skip DDL while the index lock is held")
	}
	unblock()
	if err := <-creator; err != nil {
		t.Fatal(err)
	}
	if creates.Load() != 1 {
		t.Fatalf("concurrent index creations=%d", creates.Load())
	}
	if err := ensureDiyRankingMonthlyIndex(db); err != nil {
		t.Fatal(err)
	}
	var columns []string
	if err := db.Raw(`SELECT column_name FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'static_with_timer_ranks' AND index_name = ?
		ORDER BY seq_in_index`, diyRankingMonthlySnapshotIndex).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(columns, []string{"wca_id", "event_id", "year", "month", "week", "single", "average"}) {
		t.Fatalf("covering index columns=%v", columns)
	}
	if _, err := w.GetDiyRankingMonthlyTrend(context.Background(), []string{"2020AAAA01", "2020BBBB01"}, "333", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "FORCE INDEX ("+diyRankingMonthlySnapshotIndex+")") {
		t.Fatalf("indexed query=%s", query)
	}
	var plan []struct {
		Table string
		Type  string
		Key   string
		Extra string
	}
	if err := db.Raw("EXPLAIN "+query, args...).Scan(&plan).Error; err != nil {
		t.Fatal(err)
	}
	foundLookup := false
	for _, row := range plan {
		if row.Table == "s" {
			foundLookup = true
			if row.Type != "ref" || row.Key != diyRankingMonthlySnapshotIndex || !strings.Contains(row.Extra, "Using index") {
				t.Fatalf("snapshot access must use a covering lookup, plan=%+v", plan)
			}
		}
	}
	if !foundLookup {
		t.Fatalf("missing snapshot index lookup, plan=%+v", plan)
	}
}

func TestDiyRankingMonthlyIndexMaintenance(t *testing.T) {
	db := testutil.OpenMySQL(t)
	w := &wca{db: db}
	var attempts atomic.Int64
	if err := db.Callback().Raw().Before("gorm:raw").Register("test:monthly_index_retry", func(tx *gorm.DB) {
		if strings.HasPrefix(tx.Statement.SQL.String(), "CREATE INDEX "+diyRankingMonthlySnapshotIndex) && attempts.Add(1) == 1 {
			tx.AddError(errors.New("temporary index build failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	checked := make(chan struct{})
	var checkedOnce sync.Once
	if err := db.Callback().Row().After("gorm:row").Register("test:monthly_index_table", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "information_schema.tables") {
			checkedOnce.Do(func() { close(checked) })
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		w.maintainDiyRankingMonthlyIndex(db, 5*time.Millisecond)
		close(done)
	}()
	t.Cleanup(func() {
		w.dbMutex.Lock()
		w.db = nil
		w.dbMutex.Unlock()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("index maintenance did not stop after a database switch")
		}
	})
	select {
	case <-checked:
	case <-time.After(5 * time.Second):
		t.Fatal("index maintenance did not check for the snapshot table")
	}
	if err := db.AutoMigrate(&types.StaticWithTimerRank{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("index maintenance did not recover after the table became available")
	}
	if attempts.Load() != 2 || !db.Migrator().HasIndex(&types.StaticWithTimerRank{}, diyRankingMonthlySnapshotIndex) {
		t.Fatalf("index maintenance attempts=%d", attempts.Load())
	}
}

func TestDiyRankingMonthlyCache(t *testing.T) {
	db := testutil.OpenMySQL(t)
	w := &wca{db: db, cache: cache.New(5*time.Minute, 0)}
	const a, b = "2020AAAA01", "2020BBBB01"
	ctx := context.Background()
	if _, err := w.GetDiyRankingMonthlyTrend(ctx, []string{a, b}, "333", true); err == nil {
		t.Fatal("missing snapshots must fail")
	}
	if err := db.AutoMigrate(&types.StaticWithTimerRank{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]types.StaticWithTimerRank{
		{WcaID: a, EventID: "333", Year: 2020, Month: 1, Single: 800, Average: 1000},
		{WcaID: b, EventID: "333", Year: 2020, Month: 1, Single: 900, Average: 1200},
		{WcaID: a, EventID: "222", Year: 2020, Month: 1, Single: 200, Average: 400},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int64
	if err := db.Callback().Row().After("gorm:row").Register("test:monthly_cache", func(*gorm.DB) {
		queries.Add(1)
	}); err != nil {
		t.Fatal(err)
	}
	check := func(ids []string, event string, average bool, mean float64) []types.DiyRankingMonthlyPoint {
		t.Helper()
		points, err := w.GetDiyRankingMonthlyTrend(ctx, ids, event, average)
		if err != nil || len(points) != 1 || points[0].Mean != mean {
			t.Fatalf("points=%+v err=%v want mean=%v", points, err, mean)
		}
		return points
	}
	ids := []string{b, a, b}
	points := check(ids, "333", true, 1100)
	if !slices.Equal(ids, []string{b, a, b}) {
		t.Fatalf("mutated roster=%v", ids)
	}
	points[0].Mean = 1
	before := queries.Load()
	check([]string{a, b}, "333", true, 1100)
	if queries.Load() != before {
		t.Fatal("the same roster must reuse the cached result")
	}
	check([]string{a}, "333", true, 1000)
	check([]string{a, b}, "333", false, 850)
	check([]string{a}, "222", true, 400)
	if points, err := w.GetDiyRankingMonthlyTrend(ctx, []string{a}, "444", true); err != nil || points == nil || len(points) != 0 {
		t.Fatalf("empty cached series=%+v err=%v", points, err)
	}
	if points, err := w.GetDiyRankingMonthlyTrend(ctx, []string{a}, "444", true); err != nil || points == nil || len(points) != 0 {
		t.Fatalf("empty cache hit=%+v err=%v", points, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := w.GetDiyRankingMonthlyTrend(canceled, []string{a, b}, "333", true); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cached request err=%v", err)
	}
	if err := db.Model(&types.StaticWithTimerRank{}).Where("wca_id = ? AND event_id = ?", a, "333").Update("average", 800).Error; err != nil {
		t.Fatal(err)
	}
	check([]string{a, b}, "333", true, 1100)
	w.dbMutex.Lock()
	w.db = db.Session(&gorm.Session{NewDB: true})
	w.dbMutex.Unlock()
	check([]string{a, b}, "333", true, 1000)
	w.cache.Flush()
	check([]string{a}, "333", true, 800)
}

func TestDiyRankingMonthlyConcurrentCache(t *testing.T) {
	for _, scenario := range []string{"success", "canceled leader", "failed leader"} {
		t.Run(scenario, func(t *testing.T) {
			db := testutil.OpenMySQL(t)
			if err := db.AutoMigrate(&types.StaticWithTimerRank{}); err != nil {
				t.Fatal(err)
			}
			const id = "2020AAAA01"
			if err := db.Create(&types.StaticWithTimerRank{
				WcaID: id, EventID: "333", Year: 2020, Month: 1, Average: 1000,
			}).Error; err != nil {
				t.Fatal(err)
			}
			w := &wca{db: db, cache: cache.New(5*time.Minute, 0)}
			var queries atomic.Int64
			started, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer unblock()
			forcedError := errors.New("temporary monthly query failure")
			if err := db.Callback().Row().Before("gorm:row").Register("test:monthly_concurrent_query", func(tx *gorm.DB) {
				callbacks.BuildQuerySQL(tx)
				if strings.Contains(tx.Statement.SQL.String(), "snapshot_order") && queries.Add(1) == 1 {
					close(started)
					<-release
					if scenario == "failed leader" {
						tx.AddError(forcedError)
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			leaderCtx, cancelLeader := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancelLeader()
			leader := make(chan error, 1)
			go func() {
				_, err := w.GetDiyRankingMonthlyTrend(leaderCtx, []string{id}, "333", true)
				leader <- err
			}()
			select {
			case <-started:
			case err := <-leader:
				t.Fatalf("monthly query returned before SQL started: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatal("monthly query did not start")
			}
			waiterCtx, cancelWaiter := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancelWaiter()
			if _, err := w.GetDiyRankingMonthlyTrend(waiterCtx, []string{id}, "333", true); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("canceled waiter err=%v", err)
			}
			var group sync.WaitGroup
			for i := 0; i < 16; i++ {
				group.Go(func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					points, err := w.GetDiyRankingMonthlyTrend(ctx, []string{id, id}, "333", true)
					if err != nil || len(points) != 1 || points[0].Mean != 1000 {
						t.Errorf("concurrent monthly points=%+v err=%v", points, err)
					}
				})
			}
			if scenario == "canceled leader" {
				cancelLeader()
			}
			unblock()
			leaderError := <-leader
			group.Wait()
			wantQueries := int64(1)
			switch scenario {
			case "success":
				if leaderError != nil {
					t.Fatal(leaderError)
				}
			case "canceled leader":
				wantQueries = 2
				if !errors.Is(leaderError, context.Canceled) {
					t.Fatalf("leader err=%v", leaderError)
				}
			case "failed leader":
				wantQueries = 2
				if !errors.Is(leaderError, forcedError) {
					t.Fatalf("leader err=%v", leaderError)
				}
			}
			if queries.Load() != wantQueries {
				t.Fatalf("monthly queries=%d want=%d", queries.Load(), wantQueries)
			}
			w.monthlyQueries.Range(func(key, _ any) bool {
				t.Errorf("monthly query remained pending for %v", key)
				return true
			})
		})
	}
}
