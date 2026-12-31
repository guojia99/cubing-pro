package wca

import (
	"fmt"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

type summaryRankSnapshot struct {
	types.StaticWithTimerRank
	ContinentID string
}

func summaryBestRanks(db *gorm.DB, report *types.PlayerSummary) error {
	if len(report.Meets) == 0 {
		return nil
	}
	var rows []summaryRankSnapshot
	err := db.Table("static_with_timer_ranks r").Select("r.*, c.continent_id").
		Joins("LEFT JOIN countries c ON c.id = r.country").
		Where("r.wca_id = ? AND r.year BETWEEN ? AND ?", report.WcaID, report.FirstYear, report.Year).
		Order("r.year, r.month, r.event_id, r.week DESC").Scan(&rows).Error
	if err != nil {
		return err
	}
	for i := range report.Periods {
		p := &report.Periods[i]
		if p.Competitions > 0 {
			p.BestRanks = bestRanksForPeriod(rows, p.StartYear, report.Year)
		}
	}
	return nil
}

var summaryContinentCodes = map[string]string{
	"_Asia": "ASR", "_Europe": "ER", "_Africa": "AfR", "_Oceania": "OcR",
	"_North America": "NAR", "_South America": "SAR",
}

// Rows are chronological, then by event and newest week first. Keep the
// first occurrence of a tied rank, independently for each geographic scope.
func bestRanksForPeriod(rows []summaryRankSnapshot, startYear, endYear int) []types.SummaryRank {
	var best [3]types.SummaryRank
	for i, r := range rows {
		if r.Year < startYear || r.Year > endYear || r.Month < 1 || r.Month > 12 || r.EventID == "" {
			continue
		}
		if i > 0 && rows[i-1].Year == r.Year && rows[i-1].Month == r.Month && rows[i-1].EventID == r.EventID {
			continue // only the last available snapshot of each month
		}
		continent := summaryContinentCodes[r.ContinentID]
		if continent == "" {
			continent = "CR"
		}
		scopes := [3]string{"NR", continent, "WR"}
		consider := func(kind string, value int, ranks [3]int) {
			if value <= 0 {
				return
			}
			for j, rank := range ranks {
				if rank > 0 && (best[j].Rank == 0 || rank < best[j].Rank) {
					best[j] = types.SummaryRank{Scope: scopes[j], Rank: rank, EventID: r.EventID,
						Kind: kind, Best: value, Month: fmt.Sprintf("%04d-%02d", r.Year, r.Month)}
				}
			}
		}
		consider("single", r.Single, [3]int{r.SingleCountryRank, r.SingleContinentRank, r.SingleWorldRank})
		consider("average", r.Average, [3]int{r.AvgCountryRank, r.AvgContinentRank, r.AvgWorldRank})
	}
	ranks := make([]types.SummaryRank, 0, len(best))
	for _, rank := range best {
		if rank.Rank > 0 {
			ranks = append(ranks, rank)
		}
	}
	return ranks
}
