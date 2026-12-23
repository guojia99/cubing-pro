package wca

import (
	"sync"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

// Each metric uses its own record and population.
type rankStats struct {
	Total    int
	Best     int
	TopTimes *types.WorldTopTimes
	Top3     int // Special-event top three, outside the speed scale.
}

// WCA rank tables are immutable until sync replaces the database handle.
// Publish read-only maps so simultaneous profile requests share the same snapshot.
type worldRankCountCache struct {
	mu                sync.Mutex
	db                *gorm.DB
	singles, averages map[string]rankStats
	participants      map[string]int
	targets           types.RatingTargets
}

func (c *worldRankCountCache) forDB(db *gorm.DB) (map[string]rankStats, map[string]rankStats, map[string]int, types.RatingTargets) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db != db {
		c.db, c.singles, c.averages, c.participants, c.targets = db, nil, nil, nil, nil
	}
	if c.singles == nil {
		c.singles = loadRankStats(db.Model(&types.RanksSingle{}))
	}
	if c.averages == nil {
		c.averages = loadRankStats(db.Model(&types.RanksAverage{}))
	}
	if c.participants == nil {
		for _, event := range blindEvents {
			if c.singles[event].Total > 0 || c.averages[event].Total > 0 {
				c.participants = loadBlindParticipants(db)
				break
			}
		}
	}
	if c.targets == nil && c.singles != nil && c.averages != nil {
		c.targets = c.loadRatingTargets(db)
	}
	return c.singles, c.averages, c.participants, c.targets
}

func loadRankStats(query *gorm.DB) map[string]rankStats {
	var rows []struct {
		EventID             string
		Total               int
		Best                int
		types.WorldTopTimes `gorm:"embedded"`
	}
	// A tie can skip the Nth rank. The slowest PB with rank <= N still gives
	// the Nth person's time. Collect all cutoffs during the same table scan.
	if err := query.Select(`event_id, COUNT(*) AS total, MIN(best) AS best,
		MAX(CASE WHEN world_rank <= 3 THEN best ELSE 0 END) AS top3,
		MAX(CASE WHEN world_rank <= 10 THEN best ELSE 0 END) AS top10,
		MAX(CASE WHEN world_rank <= 25 THEN best ELSE 0 END) AS top25,
		MAX(CASE WHEN world_rank <= 50 THEN best ELSE 0 END) AS top50,
		MAX(CASE WHEN world_rank <= 200 THEN best ELSE 0 END) AS top200,
		MAX(CASE WHEN world_rank <= 1000 THEN best ELSE 0 END) AS top1000`).
		Where("best > 0 AND world_rank > 0").
		Group("event_id").Scan(&rows).Error; err != nil {
		// Keep the profile available, omit the count and retry on the next request.
		return nil
	}
	counts := make(map[string]rankStats, len(rows))
	for _, row := range rows {
		stats := rankStats{Total: row.Total, Best: row.Best}
		// Keep the last performance tier within the fastest fifth of the field.
		switch row.EventID {
		case "333fm":
			stats.Top3 = row.Top3
		case "222", "333", "444", "555", "666", "777", "333oh", "minx", "pyram", "skewb", "clock", "sq1", "fto", "FTO":
			if row.Total >= 5000 {
				times := row.WorldTopTimes
				stats.TopTimes = &times
			}
		}
		counts[row.EventID] = stats
	}
	return counts
}

var blindEvents = []string{"333bf", "444bf", "555bf", "333mbf"}

// Both metrics share the same denominator. Count each competitor once per
// event, including those with only DNFs (-1), excluding DNS (-2) and blanks.
func loadBlindParticipants(db *gorm.DB) map[string]int {
	var rows []struct {
		EventID string
		Total   int
	}
	if err := db.Model(&types.Result{}).Select("event_id, COUNT(DISTINCT person_id) AS total").
		Where("event_id IN ? AND person_id <> '' AND (best > 0 OR best = -1)", blindEvents).
		Group("event_id").Scan(&rows).Error; err != nil {
		return nil // Retain the rank statistics and retry on the next request.
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.EventID] = row.Total
	}
	return counts
}
