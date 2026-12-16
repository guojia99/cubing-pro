package wca

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	drivermysql "github.com/go-sql-driver/mysql"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

const diyRankingCompetitionDay = `CASE WHEN c.end_year > 0 AND c.end_month > 0 AND c.end_day > 0
	THEN c.end_year * 10000 + c.end_month * 100 + c.end_day
	ELSE c.year * 10000 + c.month * 100 + c.day END`

func formatDiyRankingCompetitionDay(day int) string {
	if day == 0 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", day/10000, day/100%100, day%100)
}

func (w *wca) GetDiyRankingRecordSummary(ctx context.Context, ids []string) ([]types.DiyRankingRecordSummary, error) {
	items := make([]types.DiyRankingRecordSummary, 0, len(wcaEventsList))
	for _, event := range wcaEventsList {
		items = append(items, types.DiyRankingRecordSummary{
			EventID: event, Single: []types.DiyRankingHistoricRecord{}, Average: []types.DiyRankingHistoricRecord{},
		})
	}
	if len(ids) == 0 {
		return items, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, errors.New("WCA database unavailable")
	}
	db = db.WithContext(ctx)
	for _, average := range []bool{false, true} {
		metric := "r.best"
		if average {
			metric = "r.average"
		}
		eligible := db.Table("results AS r").
			Select(`r.id, r.person_id, r.person_name, r.event_id, r.round_type_id, r.competition_id,
				c.name AS competition_name, `+diyRankingCompetitionDay+` AS competition_day, `+metric+` AS score,
				MIN(`+metric+`) OVER (PARTITION BY r.event_id) AS event_best,
				ROW_NUMBER() OVER (PARTITION BY r.event_id, r.person_id ORDER BY `+metric+", "+diyRankingCompetitionDay+`,
					r.competition_id, rt.rank, r.id) AS person_order`).
			Joins("JOIN competitions AS c ON c.id = r.competition_id").
			Joins("JOIN round_types AS rt ON rt.id = r.round_type_id").
			Where("r.person_id IN ? AND r.event_id IN ? AND "+metric+" > 0", ids, wcaEventsList)
		if average {
			eligible = eligible.Where("r.event_id <> '333mbf'")
		}
		var rows []struct {
			types.DiyRankingHistoricRecord
			EventID        string
			CompetitionDay int
		}
		err := db.Table("(?) AS records", eligible).
			Select("records.*, COALESCE(p.name, records.person_name, '') AS name").
			Joins("LEFT JOIN persons AS p ON p.wca_id = records.person_id AND p.sub_id = 1").
			Where("score = event_best AND person_order = 1").
			Order("records.event_id, records.person_id").Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			row.CompetitionDate = formatDiyRankingCompetitionDay(row.CompetitionDay)
			entry := &items[slices.Index(wcaEventsList, row.EventID)]
			if average {
				entry.Average = append(entry.Average, row.DiyRankingHistoricRecord)
			} else {
				entry.Single = append(entry.Single, row.DiyRankingHistoricRecord)
			}
		}
	}
	return items, nil
}

func (w *wca) GetDiyRankingRecordHistory(ctx context.Context, ids []string, event string, average bool) ([]types.DiyRankingHistoricRecord, error) {
	items := []types.DiyRankingHistoricRecord{}
	if len(ids) == 0 || (event == "333mbf" && average) {
		return items, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, errors.New("WCA database unavailable")
	}
	db = db.WithContext(ctx)
	metric := "r.best"
	if average {
		metric = "r.average"
	}
	// WCA dates are per competition. Use its end date followed by the official round order.
	rounds := db.Table("results AS r").Select(`r.id, r.person_id, r.person_name, r.competition_id, r.round_type_id,
		`+metric+` AS score, c.name AS competition_name, `+diyRankingCompetitionDay+` AS competition_day,
		MIN(`+metric+`) OVER (PARTITION BY r.competition_id, r.round_type_id) AS round_best,
		DENSE_RANK() OVER (ORDER BY `+diyRankingCompetitionDay+`, r.competition_id, rt.rank, r.round_type_id) AS round_order`).
		Joins("JOIN competitions AS c ON c.id = r.competition_id").
		Joins("JOIN round_types AS rt ON rt.id = r.round_type_id").
		Where("r.person_id IN ? AND r.event_id = ? AND "+metric+" > 0", ids, event)
	history := db.Table("(?) AS round_scores", rounds).Select(`round_scores.*,
		MIN(score) OVER (ORDER BY round_order RANGE BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS previous_best`)
	var rows []struct {
		types.DiyRankingHistoricRecord
		CompetitionDay int
	}
	err := db.Table("(?) AS history", history).
		Select("history.*, COALESCE(p.name, history.person_name, '') AS name").
		Joins("LEFT JOIN persons AS p ON p.wca_id = history.person_id AND p.sub_id = 1").
		Where("score = round_best AND (previous_best IS NULL OR score < previous_best)").
		Order("round_order DESC, history.person_id, history.id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		row.CompetitionDate = formatDiyRankingCompetitionDay(row.CompetitionDay)
		items = append(items, row.DiyRankingHistoricRecord)
	}
	return items, nil
}

// The exported final flag includes one-round and combined finals. Keep the published positions.
func diyRankingPodiums(db *gorm.DB, ids []string, event string) *gorm.DB {
	q := db.Table("results AS r").
		Joins("JOIN round_types AS rt ON rt.id = r.round_type_id AND rt.final = TRUE").
		Where("r.person_id IN ? AND r.pos BETWEEN 1 AND 3 AND r.best > 0", ids)
	if event != "" {
		q = q.Where("r.event_id = ?", event)
	}
	return q
}

func (w *wca) GetDiyRankingPodiumStandings(ctx context.Context, ids []string, query types.DiyRankingPodiumQuery) ([]types.DiyRankingPodiumStanding, error) {
	rows := []types.DiyRankingPodiumStanding{}
	if len(ids) == 0 {
		return rows, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, errors.New("WCA database unavailable")
	}
	db = db.WithContext(ctx)
	medals := diyRankingPodiums(db, ids, query.Event).Select(`r.person_id, MAX(r.person_name) AS person_name,
		SUM(r.pos = 1) AS gold, SUM(r.pos = 2) AS silver, SUM(r.pos = 3) AS bronze`).Group("r.person_id")
	err := db.Table("(?) AS medals", medals).
		Select("medals.*, COALESCE(p.name, medals.person_name, '') AS name").
		Joins("LEFT JOIN persons AS p ON p.wca_id = medals.person_id AND p.sub_id = 1").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		row.Points = 3*row.Gold + 2*row.Silver + row.Bronze
	}
	score := func(row types.DiyRankingPodiumStanding) int {
		switch query.Medal {
		case 1:
			return row.Gold
		case 2:
			return row.Silver
		case 3:
			return row.Bronze
		default:
			return row.Points
		}
	}
	rows = slices.DeleteFunc(rows, func(row types.DiyRankingPodiumStanding) bool { return score(row) == 0 })
	slices.SortFunc(rows, func(a, b types.DiyRankingPodiumStanding) int {
		return cmp.Or(cmp.Compare(score(b), score(a)), cmp.Compare(a.WcaID, b.WcaID))
	})
	for i := range rows {
		rows[i].Rank = i + 1
		if i > 0 && score(rows[i]) == score(rows[i-1]) {
			rows[i].Rank = rows[i-1].Rank
		}
	}
	return rows, nil
}

func (w *wca) GetDiyRankingPodiumResults(ctx context.Context, ids []string, query types.DiyRankingPodiumQuery) ([]types.DiyRankingPodiumResult, int64, error) {
	items := []types.DiyRankingPodiumResult{}
	if playerID := strings.ToUpper(strings.TrimSpace(query.WcaID)); playerID != "" {
		if !slices.Contains(ids, playerID) {
			return items, 0, nil
		}
		ids = []string{playerID}
	}
	if len(ids) == 0 {
		return items, 0, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, 0, errors.New("WCA database unavailable")
	}
	q := diyRankingPodiums(db.WithContext(ctx), ids, query.Event).Session(&gorm.Session{})
	if query.Medal > 0 {
		q = q.Where("r.pos = ?", query.Medal).Session(&gorm.Session{})
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	size := query.Size
	if size <= 0 {
		size = types.DefaultDiyRankingPageSize
	}
	size = min(size, 100)
	page := max(1, query.Page)
	if total == 0 || int64(page-1) > (total-1)/int64(size) {
		return items, total, nil
	}
	var rows []struct {
		types.DiyRankingPodiumResult
		CompetitionDay int
	}
	err := q.Select(`r.id, r.event_id, r.pos, r.best, r.average, r.person_id, r.competition_id,
		COALESCE(p.name, r.person_name, '') AS name, c.name AS competition_name, ` + diyRankingCompetitionDay + " AS competition_day").
		Joins("LEFT JOIN persons AS p ON p.wca_id = r.person_id AND p.sub_id = 1").
		Joins("LEFT JOIN competitions AS c ON c.id = r.competition_id").
		Order("competition_day DESC, r.competition_id, r.event_id, r.pos, r.person_id, r.id").
		Offset((page - 1) * size).Limit(size).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		row.CompetitionDate = formatDiyRankingCompetitionDay(row.CompetitionDay)
		items = append(items, row.DiyRankingPodiumResult)
	}
	return items, total, nil
}

func (w *wca) GetDiyRankingMonthlyTrend(ctx context.Context, ids []string, event string, average bool) ([]types.DiyRankingMonthlyPoint, error) {
	points := []types.DiyRankingMonthlyPoint{}
	if len(ids) == 0 || (event == "333mbf" && average) {
		return points, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, errors.New("WCA database unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	// A database switch or roster edit must bypass results from the previous dataset.
	key := fmt.Sprintf("DiyRankingMonthlyTrend:%p:%s:%t:%x", db, event, average, sha256.Sum256([]byte(strings.Join(ids, ","))))
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if w.cache != nil {
			if cached, ok := w.cache.Get(key); ok {
				return slices.Clone(cached.([]types.DiyRankingMonthlyPoint)), nil
			}
		}
		done := make(chan struct{})
		pending, loaded := w.monthlyQueries.LoadOrStore(key, done)
		if !loaded {
			defer func() {
				w.monthlyQueries.Delete(key)
				close(done)
			}()
			// The previous query may have filled the cache between lookup and ownership.
			if w.cache != nil {
				if cached, ok := w.cache.Get(key); ok {
					return slices.Clone(cached.([]types.DiyRankingMonthlyPoint)), nil
				}
			}
			break
		}
		// Each waiter can cancel independently. Failed queries leave the next caller free to retry.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-pending.(chan struct{}):
		}
	}
	metric := "single"
	if average {
		metric = "average"
	}
	value := metric
	if event == "333mbf" {
		// The leading digits encode 99 minus net points. Time and missed cubes are tiebreaks.
		value = "99 - (single DIV 10000000)"
	}
	db = db.WithContext(ctx)
	table := "static_with_timer_ranks AS s"
	// Old exports can have stale cardinality estimates and choose a scan of the entire event.
	// Prefer the covering index, with the existing person index available during migration.
	for _, index := range []string{diyRankingMonthlySnapshotIndex, "idx_wca_id"} {
		if db.Migrator().HasIndex(&types.StaticWithTimerRank{}, index) {
			table += " FORCE INDEX (" + index + ")"
			break
		}
	}
	memberArgs := make([]any, len(ids))
	for i, id := range ids {
		memberArgs[i] = id
	}
	members := db.Raw("SELECT ? AS wca_id"+strings.Repeat(" UNION SELECT ?", len(ids)-1), memberArgs...)
	// Drive indexed lookups from the roster even when stale statistics underestimate the table size.
	// UNION also preserves IN's treatment of IDs that differ only by letter case.
	snapshots := db.Table("(?) AS members STRAIGHT_JOIN "+table+" ON s.wca_id = members.wca_id", members).
		Select("s.year, s.month, s."+metric+", ROW_NUMBER() OVER (PARTITION BY s.wca_id, s.year, s.month ORDER BY s.week DESC) AS snapshot_order").
		Where("s.event_id = ?", event)
	err := db.Table("(?) AS snapshots", snapshots).
		Select("year, month, AVG(" + value + ") AS mean, COUNT(*) AS count").
		Where("snapshot_order = 1 AND " + metric + " > 0").
		Group("year, month").Order("year, month").Scan(&points).Error
	if err == nil && w.cache != nil {
		w.cache.Set(key, slices.Clone(points), 5*time.Minute)
	}
	return points, err
}

const diyRankingMonthlySnapshotIndex = "idx_diy_monthly_snapshot"

func ensureDiyRankingMonthlyIndex(db *gorm.DB) error {
	// Named locks are connection-scoped and coordinate API, gateway, robot and sync processes.
	return db.Connection(func(conn *gorm.DB) error {
		conn = conn.Session(&gorm.Session{NewDB: true})
		var database string
		if err := conn.Raw("SELECT DATABASE()").Scan(&database).Error; err != nil {
			return err
		}
		databaseHash := sha256.Sum256([]byte(database))
		lockName := fmt.Sprintf("diy_monthly:%x", databaseHash[:16])
		var acquired sql.NullInt64
		if err := conn.Raw("SELECT GET_LOCK(?, 0)", lockName).Scan(&acquired).Error; err != nil {
			return err
		}
		if !acquired.Valid {
			return fmt.Errorf("failed to acquire DIY monthly snapshot index lock for %s", database)
		}
		if acquired.Int64 != 1 {
			log.Printf("DIY monthly snapshot index maintenance already running for database %s", database)
			return nil
		}
		defer func() {
			if err := conn.Exec("DO RELEASE_LOCK(?)", lockName).Error; err != nil {
				log.Printf("failed to release DIY monthly snapshot index lock for database %s: %v", database, err)
			}
		}()

		migrator := conn.Migrator()
		if !migrator.HasTable(&types.StaticWithTimerRank{}) || migrator.HasIndex(&types.StaticWithTimerRank{}, diyRankingMonthlySnapshotIndex) {
			return nil
		}
		started := time.Now()
		log.Printf("creating DIY monthly snapshot index %s in database %s", diyRankingMonthlySnapshotIndex, database)
		err := conn.Exec("CREATE INDEX " + diyRankingMonthlySnapshotIndex + ` ON static_with_timer_ranks
			(wca_id, event_id, year, month, week, single, average) ALGORITHM=INPLACE LOCK=NONE`).Error
		var mysqlErr *drivermysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1061 {
			// An older service or manual migration may have created the same index.
			err = nil
		}
		if err != nil {
			return fmt.Errorf("create DIY monthly snapshot index in database %s after %v: %w", database, time.Since(started), err)
		}
		log.Printf("DIY monthly snapshot index ready in database %s after %v", database, time.Since(started))
		return nil
	})
}

func (w *wca) maintainDiyRankingMonthlyIndex(db *gorm.DB, retryInterval time.Duration) {
	for db == w.currentDB() {
		if err := ensureDiyRankingMonthlyIndex(db); err != nil {
			log.Printf("failed to add DIY monthly snapshot index, retrying in %v: %v", retryInterval, err)
		} else if db.Migrator().HasIndex(&types.StaticWithTimerRank{}, diyRankingMonthlySnapshotIndex) {
			return
		}
		time.Sleep(retryInterval)
	}
}
