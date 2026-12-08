package _interface

import (
	"cmp"
	"math"
	"slices"

	wca_utils "github.com/guojia99/cubing-pro/src/internel/database/model/wca/utils"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

type DiyRankingEventStats struct {
	MemberCount int                   `json:"member_count"`
	Single      DiyRankingScoreStats  `json:"single"`
	Average     *DiyRankingScoreStats `json:"average,omitempty"`
}

type DiyRankingScoreStats struct {
	Count        int                      `json:"count"`
	Median       float64                  `json:"median"`
	Best         int                      `json:"best"`
	Distribution []DiyRankingDistribution `json:"distribution"`
}

type DiyRankingDistribution struct {
	From  int `json:"from"`
	To    int `json:"to"`
	Count int `json:"count"`
}

func DiyRankingStatistics(people []types.DiyRankingPerson, event string) DiyRankingEventStats {
	singles := make([]int, 0, len(people))
	averages := make([]int, 0, len(people))
	multiBlind := event == "333mbf"
	for _, person := range people {
		record := person.Records[event]
		if record.Single > 0 {
			score := record.Single
			if multiBlind {
				solved, attempted, _, _ := wca_utils.Get333MBFResult(score)
				score = 2*solved - attempted
			}
			singles = append(singles, score)
		}
		if record.Average > 0 && !multiBlind {
			averages = append(averages, record.Average)
		}
	}
	stats := DiyRankingEventStats{MemberCount: len(people), Single: diyRankingScoreStats(singles, multiBlind)}
	if !multiBlind {
		average := diyRankingScoreStats(averages, false)
		stats.Average = &average
	}
	return stats
}

func diyRankingScoreStats(scores []int, higherIsBetter bool) DiyRankingScoreStats {
	stats := DiyRankingScoreStats{Count: len(scores), Distribution: []DiyRankingDistribution{}}
	if len(scores) == 0 {
		return stats
	}
	slices.Sort(scores)
	low, high := scores[0], scores[len(scores)-1]
	stats.Best = low
	if higherIsBetter {
		stats.Best = high
	}
	stats.Median = (float64(scores[(len(scores)-1)/2]) + float64(scores[len(scores)/2])) / 2

	span := high - low + 1
	targetBins := min(8, int(math.Ceil(math.Sqrt(float64(len(scores))))))
	width := (span + targetBins - 1) / targetBins
	stats.Distribution = make([]DiyRankingDistribution, (span+width-1)/width)
	for i := range stats.Distribution {
		from := low + i*width
		stats.Distribution[i] = DiyRankingDistribution{From: from, To: min(from+width-1, high)}
	}
	for _, score := range scores {
		stats.Distribution[(score-low)/width].Count++
	}
	if higherIsBetter {
		slices.Reverse(stats.Distribution)
	}
	return stats
}

type DiyRankingCoverageRow struct {
	Rank   int      `json:"rank"`
	WcaID  string   `json:"wca_id"`
	Name   string   `json:"name"`
	Events []string `json:"events"`
}

func DiyRankingCoverage(people []types.DiyRankingPerson, events []string) []DiyRankingCoverageRow {
	rows := make([]DiyRankingCoverageRow, 0, len(people))
	for _, person := range people {
		var covered []string
		for _, event := range events {
			record := person.Records[event]
			if record.Single > 0 || (event != "333mbf" && record.Average > 0) {
				covered = append(covered, event)
			}
		}
		if len(covered) > 0 {
			rows = append(rows, DiyRankingCoverageRow{WcaID: person.WcaID, Name: person.Name, Events: covered})
		}
	}
	slices.SortFunc(rows, func(a, b DiyRankingCoverageRow) int {
		return cmp.Or(cmp.Compare(len(b.Events), len(a.Events)), cmp.Compare(a.WcaID, b.WcaID))
	})
	for i := range rows {
		rows[i].Rank = i + 1
		if i > 0 && len(rows[i].Events) == len(rows[i-1].Events) {
			rows[i].Rank = rows[i-1].Rank
		}
	}
	return rows
}
