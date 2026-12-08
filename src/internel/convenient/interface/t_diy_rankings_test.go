package _interface

import (
	"math"
	"slices"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

func TestDiyRankingAggregates(t *testing.T) {
	const a, b, c = "2020AAAA01", "2020BBBB01", "2020CCCC01"
	people := []types.DiyRankingPerson{
		{Person: types.Person{WcaID: a, Name: "Same"}, Records: map[string]types.DiyRankingRecord{
			"333": {Single: 800, Average: 1000}, "333fm": {Single: 25, Average: 2800}, "333mbf": {Single: 790300003},
		}},
		{Person: types.Person{WcaID: b, Name: "Same"}, Records: map[string]types.DiyRankingRecord{
			"333": {Single: 800, Average: 1000}, "333fm": {Single: 30, Average: 2500}, "333mbf": {Single: 790350003},
		}},
		{Person: types.Person{WcaID: c}, Records: map[string]types.DiyRankingRecord{
			"333": {Single: 950, Average: 1200},
		}},
	}
	kinch := DiyRankingKinch(people, []string{"333"})
	if len(kinch) != 3 || kinch[0].Result != 100 || kinch[0].WcaID != a || kinch[1].Rank != 1 || kinch[2].Rank != 3 ||
		math.Abs(kinch[2].Result-1000.0/12) > 1e-9 {
		t.Fatalf("KinCh ties and roster scope: %+v", kinch)
	}
	kinch = DiyRankingKinch([]types.DiyRankingPerson{people[1], people[0], people[2]}, []string{"333"})
	if len(kinch) != 3 || kinch[0].WcaID != a || kinch[0].Rank != 1 || kinch[1].Rank != 1 || kinch[2].Rank != 3 {
		t.Fatalf("KinCh ties with reversed roster order: %+v", kinch)
	}
	kinch = DiyRankingKinch(people, []string{"333fm"})
	if len(kinch) != 2 || kinch[0].Rank != 1 || kinch[1].Rank != 1 || kinch[0].Results[0].UseSingle == kinch[1].Results[0].UseSingle {
		t.Fatalf("fewest moves uses best relative performance: %+v", kinch)
	}
	kinch = DiyRankingKinch(people, []string{"333mbf"})
	if len(kinch) != 2 || len(kinch[0].Results) != 1 || kinch[0].WcaID != a || !(kinch[1].Result < 100) {
		t.Fatalf("multi-blind time contributes to KinCh: %+v", kinch)
	}
	sor := DiyRankingSor(people, SelectSorWithWcaIDsOption{Events: []string{"333", "333mbf"}, WithSingle: true, WithAvg: true})
	if len(sor) != 3 || sor[0].WcaID != a || sor[0].Sor != 3 || sor[1].Sor != 4 || sor[2].Sor != 9 ||
		len(sor[0].Results) != 3 || sor[2].Results[2].ResultString != "" {
		t.Fatalf("SoR ranks, missing scores and multi-blind format: %+v", sor)
	}
	only333 := DiyRankingSor(people, SelectSorWithWcaIDsOption{Events: []string{"333"}, WithAvg: true})
	if only333[0].Sor != 1 || only333[1].Rank != 1 || only333[2].Sor != 3 {
		t.Fatalf("filtered SoR: %+v", only333)
	}
}

func TestDiyRankingStatisticsAndCoverage(t *testing.T) {
	const a, b, c, d = "2020AAAA01", "2020BBBB01", "2020CCCC01", "2020DDDD01"
	people := []types.DiyRankingPerson{
		{Person: types.Person{WcaID: b}, Records: map[string]types.DiyRankingRecord{
			"333": {Single: 800, Average: -1}, "333fm": {Average: 2634}, "333mbf": {Single: 940215000},
		}},
		{Person: types.Person{WcaID: a}, Records: map[string]types.DiyRankingRecord{
			"333": {Single: 701, Average: 1100}, "333fm": {Single: 22, Average: 2617}, "333mbf": {Single: 950144501},
		}},
		{Person: types.Person{WcaID: c}, Records: map[string]types.DiyRankingRecord{
			"333": {Single: -2}, "333fm": {Single: 27}, "333mbf": {Average: 940215000},
		}},
		{Person: types.Person{WcaID: d}},
	}

	stats := DiyRankingStatistics(people, "333")
	if stats.MemberCount != 4 || stats.Single.Count != 2 || stats.Single.Best != 701 || stats.Single.Median != 750.5 ||
		!slices.Equal(stats.Single.Distribution, []DiyRankingDistribution{{701, 750, 1}, {751, 800, 1}}) ||
		stats.Average == nil || stats.Average.Count != 1 || stats.Average.Median != 1100 {
		t.Fatalf("3x3 statistics: %+v", stats)
	}
	fmc := DiyRankingStatistics(people, "333fm")
	if fmc.Single.Median != 24.5 || fmc.Average == nil || fmc.Average.Median != 2625.5 {
		t.Fatalf("fewest moves statistics: %+v", fmc)
	}
	mbf := DiyRankingStatistics(people, "333mbf")
	if mbf.Single.Count != 2 || mbf.Single.Best != 5 || mbf.Single.Median != 4.5 || mbf.Average != nil ||
		!slices.Equal(mbf.Single.Distribution, []DiyRankingDistribution{{5, 5, 1}, {4, 4, 1}}) {
		t.Fatalf("multi-blind statistics: %+v", mbf)
	}
	empty := DiyRankingStatistics(people, "pyram")
	if empty.Single.Count != 0 || len(empty.Single.Distribution) != 0 || empty.Average == nil || empty.Average.Count != 0 {
		t.Fatalf("empty event statistics: %+v", empty)
	}
	coverage := DiyRankingCoverage(people, []string{"333", "333fm", "333mbf"})
	if len(coverage) != 3 || coverage[0].Rank != 1 || coverage[0].WcaID != a || len(coverage[0].Events) != 3 ||
		coverage[1].Rank != 1 || coverage[1].WcaID != b || len(coverage[1].Events) != 3 ||
		coverage[2].Rank != 3 || coverage[2].WcaID != c || !slices.Equal(coverage[2].Events, []string{"333fm"}) {
		t.Fatalf("event coverage: %+v", coverage)
	}
}
