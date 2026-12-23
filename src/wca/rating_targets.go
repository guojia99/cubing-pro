package wca

import (
	"math"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

// Read both under the same lock so a mid-request sync cannot relabel old PBs.
func (w *wca) ratingDatabase() (*gorm.DB, string) {
	w.dbMutex.RLock()
	defer w.dbMutex.RUnlock()
	return w.db, w.dbName
}

func ratingSnapshot(name string, events types.RatingTargets) *types.RatingSnapshot {
	if len(events) == 0 {
		return nil
	}
	snapshot := &types.RatingSnapshot{Events: events}
	if date, err := time.Parse("wca_20060102", name); err == nil {
		snapshot.AsOf = date.Format(time.DateOnly)
	}
	return snapshot
}

// Match blindCompletion, blindPoints and multiBlindValue in ratingScores.ts.
// Only observed PBs are candidates. This keeps ties and multi-blind tiebreaks
// intact without sending an entire leaderboard to every player page.
func blindGrade(event string, average bool, best, rank int, stats rankStats, entrants int) int {
	if rank <= 3 {
		if average || event == "333mbf" {
			return 28
		}
		return 27
	}
	kinch := float64(stats.Best) / float64(best)
	if event == "333mbf" {
		value := func(encoded int) float64 {
			seconds := encoded / 100 % 100000
			return float64(99-encoded/10000000) + math.Max(0, 1-float64(seconds)/3600)
		}
		kinch = math.Min(1, value(best)/value(stats.Best))
	}
	floor := 2 + 16*(1-float64(stats.Total)/float64(entrants))
	relative := float64(stats.Total-rank) / float64(stats.Total-3)
	placement := math.Max(0, 1-math.Log10(float64(rank)/3)/5) * relative
	return int(floor + (27-floor)*(0.6*placement+0.4*kinch))
}

func (c *worldRankCountCache) loadRatingTargets(db *gorm.DB) types.RatingTargets {
	targets := make(types.RatingTargets)
	for metric, stats := range map[string]map[string]rankStats{"single": c.singles, "average": c.averages} {
		put := func(event string, target types.RatingMetricTargets) {
			if targets[event] == nil {
				targets[event] = make(map[string]types.RatingMetricTargets)
			}
			targets[event][metric] = target
		}
		for event, stat := range stats {
			if stat.TopTimes != nil {
				put(event, types.RatingMetricTargets{WorldBest: stat.Best, WorldTopTimes: stat.TopTimes})
			} else if event == "333fm" && stat.Top3 > 0 {
				grade := 27
				if metric == "average" {
					grade = 28
				}
				put(event, types.RatingMetricTargets{ByPoints: map[int]int{grade: stat.Top3}})
			}
		}
		var events []string
		for _, event := range blindEvents {
			if stats[event].Total > 0 && !(event == "333mbf" && metric == "average") {
				if c.participants == nil {
					return nil // Retry the missing population together with its targets.
				}
				if c.participants[event] >= stats[event].Total {
					events = append(events, event)
					put(event, types.RatingMetricTargets{ByPoints: make(map[int]int)})
				}
			}
		}
		if len(events) == 0 {
			continue
		}
		var rows []struct {
			EventID         string
			Best, WorldRank int
		}
		if err := db.Table("ranks_"+metric).Select("event_id, best, world_rank").
			Where("event_id IN ? AND best > 0 AND world_rank > 0", events).Scan(&rows).Error; err != nil {
			return nil
		}
		for _, row := range rows {
			event := row.EventID
			grade := blindGrade(event, metric == "average", row.Best, row.WorldRank, stats[event], c.participants[event])
			cutoffs := targets[event][metric].ByPoints
			cutoffs[grade] = max(cutoffs[grade], row.Best)
		}
	}
	return targets
}
