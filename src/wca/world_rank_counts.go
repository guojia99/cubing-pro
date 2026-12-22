package wca

import (
	"sync"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

// WCA rank tables are immutable until sync replaces the database handle.
// Publish read-only maps so simultaneous profile requests share the two scans.
type worldRankCountCache struct {
	mu                sync.Mutex
	db                *gorm.DB
	singles, averages map[string]int
}

func (c *worldRankCountCache) forDB(db *gorm.DB) (map[string]int, map[string]int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db != db {
		c.db, c.singles, c.averages = db, nil, nil
	}
	if c.singles == nil {
		c.singles = countRankedPlayers(db.Model(&types.RanksSingle{}))
	}
	if c.averages == nil {
		c.averages = countRankedPlayers(db.Model(&types.RanksAverage{}))
	}
	return c.singles, c.averages
}

func countRankedPlayers(query *gorm.DB) map[string]int {
	var rows []struct {
		EventID string
		Total   int
	}
	// Each ranked player has one row per event. Tied players count separately.
	if err := query.Select("event_id, COUNT(*) AS total").Where("best > 0 AND world_rank > 0").
		Group("event_id").Scan(&rows).Error; err != nil {
		// Keep the profile available, omit the count and retry on the next request.
		return nil
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.EventID] = row.Total
	}
	return counts
}
