package wca

import (
	"sync"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

// Each metric uses its own record and population.
type rankStats struct {
	Total int
	Best  int
}

// WCA rank tables are immutable until sync replaces the database handle.
// Publish read-only maps so simultaneous profile requests share the two scans.
type worldRankCountCache struct {
	mu                sync.Mutex
	db                *gorm.DB
	singles, averages map[string]rankStats
}

func (c *worldRankCountCache) forDB(db *gorm.DB) (map[string]rankStats, map[string]rankStats) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db != db {
		c.db, c.singles, c.averages = db, nil, nil
	}
	if c.singles == nil {
		c.singles = loadRankStats(db.Model(&types.RanksSingle{}))
	}
	if c.averages == nil {
		c.averages = loadRankStats(db.Model(&types.RanksAverage{}))
	}
	return c.singles, c.averages
}

func loadRankStats(query *gorm.DB) map[string]rankStats {
	var rows []struct {
		EventID string
		Total   int
		Best    int
	}
	// Each ranked player has one row per event. Tied players count separately.
	if err := query.Select("event_id, COUNT(*) AS total, MIN(best) AS best").Where("best > 0 AND world_rank > 0").
		Group("event_id").Scan(&rows).Error; err != nil {
		// Keep the profile available, omit the count and retry on the next request.
		return nil
	}
	counts := make(map[string]rankStats, len(rows))
	for _, row := range rows {
		counts[row.EventID] = rankStats{Total: row.Total, Best: row.Best}
	}
	return counts
}
