package wca

import (
	"context"
	"testing"

	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

func TestDiyRankingQueries(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}, &types.Result{}, &types.Competition{}, &types.RoundType{}, &types.RanksSingle{}, &types.RanksAverage{}); err != nil {
		t.Fatal(err)
	}
	const a, b, c, outside = "2020AAAA01", "2020BBBB01", "2020CCCC01", "2020DDDD01"
	const dnf, noOpeningRound, invalid = "2020EEEE01", "2020FFFF01", "2020GGGG01"
	for _, data := range []any{
		&types.Country{ID: "TestCountry", ISO2: "TC"},
		&[]types.Person{
			{WcaID: a, SubID: 1, Name: "Same Name", CountryID: "TestCountry"},
			{WcaID: a, SubID: 2, Name: "Earlier Name"},
			{WcaID: b, SubID: 1, Name: "Same Name", CountryID: "TestCountry"},
			{WcaID: c, SubID: 1, Name: "Third"},
			{WcaID: outside, SubID: 1, Name: "Outside"},
		},
		&[]types.Competition{
			{ID: "April", Name: "April Open", Year: 2020, Month: 4, Day: 3, EndYear: 2020, EndMonth: 4, EndDay: 5},
			{ID: "June", Name: "June Open", Year: 2020, Month: 6, Day: 2},
			{ID: "July", Name: "July Open", Year: 2020, Month: 7, Day: 1},
		},
		&[]types.RoundType{
			{ID: "d", Name: "First round", Rank: 20},
			{ID: "f", Name: "Final", Rank: 99, Final: true},
		},
		&[]types.Result{
			{PersonID: a, EventID: "333", CompetitionID: "April", RoundTypeID: "f", Best: 800, Average: 1000},
			{PersonID: a, EventID: "333", CompetitionID: "April", RoundTypeID: "d", Best: 900, Average: 1200},
			{PersonID: a, EventID: "333", CompetitionID: "June", RoundTypeID: "f", Best: 500, Average: 1020},
			{PersonID: b, EventID: "333", CompetitionID: "April", RoundTypeID: "d", Best: 800},
			{PersonID: b, EventID: "333", CompetitionID: "April", RoundTypeID: "f", Best: 850, Average: 1100},
			{PersonID: c, EventID: "222", CompetitionID: "April", RoundTypeID: "f", Best: 300},
			{PersonID: c, EventID: "333", CompetitionID: "June", RoundTypeID: "f", Best: 600, Average: 850},
			{PersonID: dnf, EventID: "333", CompetitionID: "April", RoundTypeID: "d", Best: -1, Average: -1},
			{PersonID: dnf, EventID: "333", CompetitionID: "April", RoundTypeID: "f", Best: 750, Average: 900},
			{PersonID: dnf, EventID: "333", CompetitionID: "June", RoundTypeID: "f", Best: 500, Average: 650},
			{PersonID: dnf, EventID: "333", CompetitionID: "July", RoundTypeID: "f", Best: 500, Average: 800},
			{PersonID: noOpeningRound, EventID: "333", CompetitionID: "April", RoundTypeID: "f", Best: 790, Average: 980},
			{PersonID: invalid, EventID: "333", CompetitionID: "April", RoundTypeID: "d", Best: -2, Average: -2},
			{PersonID: invalid, EventID: "333", CompetitionID: "April", RoundTypeID: "f", Best: -1},
			{PersonID: outside, EventID: "333", CompetitionID: "April", RoundTypeID: "d", Best: 100},
			{PersonID: a, EventID: "333mbf", CompetitionID: "April", RoundTypeID: "f", Best: 800200004},
			{PersonID: b, EventID: "333mbf", CompetitionID: "April", RoundTypeID: "f", Best: 800200003},
		},
		&[]types.RanksSingle{
			{PersonID: a, EventID: "333", Best: 500},
			{PersonID: b, EventID: "333", Best: 800},
			{PersonID: outside, EventID: "333", Best: 100},
		},
		&types.RanksAverage{PersonID: a, EventID: "333", Best: 1000},
	} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db}
	ctx := context.Background()
	members, err := w.GetDiyRankingMembers(ctx, []string{b, a, "2020XXXX01"})
	if err != nil || len(members) != 3 || members[0].WcaID != b || members[1].Name != "Same Name" || members[1].Iso2 != "TC" || members[2].Name != "" {
		t.Fatalf("members = %+v, err = %v", members, err)
	}
	ids := []string{a, b, c}
	records, err := w.GetDiyRankingRecords(ctx, ids, []string{"333"})
	if err != nil || len(records) != 3 || records[0].Records["333"] != (types.DiyRankingRecord{Single: 500, Average: 1000}) || len(records[2].Records) != 0 {
		t.Fatalf("records = %+v, err = %v", records, err)
	}

	check := func(query types.DiyRankingQuery, total int64, ranks, scores []int) []types.DiyRankingResult {
		t.Helper()
		rows, gotTotal, err := w.GetDiyRankingResults(ctx, ids, query)
		if err != nil || gotTotal != total || len(rows) != len(ranks) {
			t.Fatalf("query %+v: rows=%+v, total=%d, err=%v", query, rows, gotTotal, err)
		}
		for i, row := range rows {
			if row.Rank != ranks[i] || row.Score != scores[i] || row.WcaID == outside {
				t.Fatalf("row %d = %+v, want rank=%d score=%d", i, row, ranks[i], scores[i])
			}
		}
		return rows
	}
	all := types.DiyRankingQuery{Event: "333", Scope: "all", Page: 1, Size: 3}
	check(all, 6, []int{1, 2, 3}, []int{500, 600, 800})
	all.Page = 2
	check(all, 6, []int{3, 5, 6}, []int{800, 850, 900})
	all.Page = 3
	check(all, 6, nil, nil)

	ids = append(ids, dnf, noOpeningRound)
	first := types.DiyRankingQuery{Event: "333", Scope: "first_competition"}
	firstRows := check(first, 3, []int{1, 2, 3}, []int{600, 800, 900})
	debut, opening := firstRows[0], firstRows[2]
	if debut.WcaID != c || debut.CompetitionID != "June" || debut.RoundTypeID != "f" || firstRows[1].WcaID != b ||
		opening.WcaID != a || opening.Name != "Same Name" || opening.CompetitionName != "April Open" ||
		opening.CompetitionDate != "2020-04-03" || opening.RoundTypeID != "d" {
		t.Fatalf("unexpected first competition data: %+v", firstRows)
	}
	first.Average = true
	check(first, 2, []int{1, 2}, []int{850, 1200})
	check(types.DiyRankingQuery{Event: "222", Scope: "first_competition"}, 1, []int{1}, []int{300})

	ids = append(ids, invalid)
	bestSingles := types.DiyRankingQuery{Event: "333", Scope: "best", Page: 1, Size: 1}
	bestSingle := check(bestSingles, 5, []int{1}, []int{500})[0]
	bestSingles.Page = 2
	tied := check(bestSingles, 5, []int{1}, []int{500})[0]
	if bestSingle.WcaID != a || bestSingle.CompetitionID != "June" || tied.WcaID != dnf || tied.CompetitionID != "June" {
		t.Fatalf("unexpected best single rows: %+v, %+v", bestSingle, tied)
	}
	bestSingles.Page = 3
	check(bestSingles, 5, []int{3}, []int{600})
	bestSingles.Page = 6
	check(bestSingles, 5, nil, nil)
	bestAverages := check(types.DiyRankingQuery{Event: "333", Scope: "best", Average: true}, 5,
		[]int{1, 2, 3, 4, 5}, []int{650, 850, 980, 1000, 1100})
	if bestAverage := bestAverages[3]; bestAverage.WcaID != a || bestAverage.CompetitionID != "April" || bestAverage.RoundTypeID != "f" {
		t.Fatalf("unexpected best average: %+v", bestAverage)
	}
	check(types.DiyRankingQuery{Event: "222", Scope: "best"}, 1, []int{1}, []int{300})

	mbf := check(types.DiyRankingQuery{Event: "333mbf"}, 2, []int{1, 2}, []int{800200003, 800200004})
	if mbf[0].WcaID != b {
		t.Fatalf("multi-blind ranking = %+v", mbf)
	}
	check(types.DiyRankingQuery{Event: "333mbf", Scope: "best"}, 2, []int{1, 2}, []int{800200003, 800200004})
	check(types.DiyRankingQuery{Event: "333mbf", Scope: "best", Average: true}, 0, nil, nil)

	lookup := types.DiyRankingQuery{Event: "333", Scope: "best", WcaID: " 2020bbbb01 "}
	check(lookup, 1, []int{5}, []int{800})
	lookup.Scope = "first_competition"
	check(lookup, 1, []int{2}, []int{800})
	lookup.Scope, lookup.Size = "all", 1
	check(lookup, 2, []int{7}, []int{800})
	lookup.Page = 2
	check(lookup, 2, []int{9}, []int{850})
	lookup.Page = 3
	check(lookup, 2, nil, nil)
	lookup.WcaID = outside
	check(lookup, 0, nil, nil)
}
