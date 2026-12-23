package wca

import (
	"context"
	"slices"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

func TestDiyRatingInputs(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.RanksAverage{}, &types.Result{}, &types.ResultAttempt{}, &types.Competition{}, &types.Championship{}); err != nil {
		t.Fatal(err)
	}
	const a, b, c, d = "2020TEST01", "2020TEST02", "2020TEST03", "2020TEST04"
	for _, data := range []any{
		&[]types.RanksSingle{
			{PersonID: a, EventID: "333", Best: 501, WorldRank: 2, CountryRank: 1},
			{PersonID: c, EventID: "333", Best: 400, WorldRank: 1},
			{PersonID: a, EventID: "fto", Best: 2570, WorldRank: 1, CountryRank: 1},
		},
		&types.RanksAverage{PersonID: a, EventID: "333", Best: 600, WorldRank: 1},
		&types.Competition{ID: "Open", Name: "Open 2021", Year: 2021, Month: 4, Day: 10},
		&types.Championship{CompetitionID: "Open", ChampionshipType: "world"},
		&[]types.Result{
			{ID: 1, PersonID: a, CompetitionID: "Open", EventID: "333", RoundTypeID: "1", Best: 550},
			{ID: 2, PersonID: a, CompetitionID: "Open", EventID: "333", RoundTypeID: "f", Pos: 1, Best: 501, RegionalSingleRecord: "NR"},
			{ID: 3, PersonID: c, CompetitionID: "Open", EventID: "333", Best: 400},
			{ID: 4, PersonID: d, CompetitionID: "Open", EventID: "333", RoundTypeID: "1", Best: -1},
		},
		&[]types.ResultAttempt{{ResultID: 2, AttemptNumber: 2, Value: -1}, {ResultID: 2, AttemptNumber: 1, Value: 501}},
	} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db}
	people, err := w.GetDiyRatingInputs(context.Background(), []string{a, b, d})
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 3 || people[c] != nil || people[b] == nil || len(people[b].Results) != 0 || len(people[b].Records) != 0 {
		t.Fatalf("unexpected roster: %+v", people)
	}
	if other := people[d]; other == nil || other.CompetitionCount != 1 || len(other.Competitions) != 1 ||
		other.Competitions[0].ID != "Open" || !slices.Equal(other.Competitions[0].ChampionshipTypes, []string{"world"}) ||
		len(other.Results) != 1 || other.Results[0].ID != 4 || len(other.Results[0].Attempts) != 0 {
		t.Fatalf("shared competition did not keep individual results separate: %+v", other)
	}
	p := people[a]
	if fto := p.Records["fto"]["single"]; fto.WorldBest != 2570 || fto.WorldCount != 1 || fto.CountryRank != 1 {
		t.Fatalf("unexpected FTO comparison: %+v", fto)
	}
	record := p.Records["333"]
	if record["single"] != (types.DiyRatingPB{Best: 501, WorldRank: 2, CountryRank: 1, WorldCount: 2, WorldBest: 400}) || record["average"].WorldCount != 1 || record["average"].WorldBest != 600 {
		t.Fatalf("bad world comparison: %+v", record)
	}
	if p.CompetitionCount != 1 || len(p.Competitions) != 1 || p.Competitions[0].StartDate != "2021-04-10" ||
		!slices.Equal(p.Competitions[0].ChampionshipTypes, []string{"world"}) {
		t.Fatalf("bad history: %+v", p.Competitions)
	}
	i := slices.IndexFunc(p.Results, func(row types.DiyRatingResult) bool { return row.ID == 2 })
	if len(p.Results) != 2 || i < 0 || p.Results[i].RegionalSingleRecord != "NR" || !slices.Equal(p.Results[i].Attempts, []int64{501, -1}) {
		t.Fatalf("bad results: %+v", p.Results)
	}
}
