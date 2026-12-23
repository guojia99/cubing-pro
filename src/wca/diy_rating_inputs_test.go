package wca

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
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
			{PersonID: a, EventID: "555bf", Best: 40000, WorldRank: 1},
			{PersonID: a, EventID: "fto", Best: 2570, WorldRank: 1, CountryRank: 1},
		},
		&types.RanksAverage{PersonID: a, EventID: "333", Best: 600, WorldRank: 1},
		&types.Competition{ID: "Open", Name: "Open 2021", Year: 2021, Month: 4, Day: 10},
		&types.Championship{CompetitionID: "Open", ChampionshipType: "world"},
		&[]types.Result{
			{ID: 1, PersonID: a, CompetitionID: "Open", EventID: "333", RoundTypeID: "1", Best: 550},
			{ID: 2, PersonID: a, CompetitionID: "Open", EventID: "333", RoundTypeID: "f", Pos: 1, Best: 501, RegionalSingleRecord: "NR"},
			{ID: 3, PersonID: c, CompetitionID: "Open", EventID: "333", Best: 400},
			{ID: 5, PersonID: a, CompetitionID: "Open", EventID: "555bf", Best: 40000},
			{ID: 6, PersonID: c, CompetitionID: "Open", EventID: "555bf", Best: -1},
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
	if blind := p.Records["555bf"]["single"]; blind.WorldCount != 1 || blind.WorldParticipants != 2 {
		t.Fatalf("world population should include non-members with DNFs: %+v", blind)
	}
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
	if len(p.Results) != 3 || i < 0 || p.Results[i].RegionalSingleRecord != "NR" || !slices.Equal(p.Results[i].Attempts, []int64{501, -1}) {
		t.Fatalf("bad results: %+v", p.Results)
	}
	if err := db.Migrator().DropTable(&types.Championship{}); err != nil {
		t.Fatal(err)
	}
	people, err = w.GetDiyRatingInputs(context.Background(), []string{a})
	if err != nil || len(people[a].Competitions) != 1 || people[a].Competitions[0].ChampionshipTypes != nil {
		t.Fatalf("export without championship metadata: %+v, err = %v", people, err)
	}
}

func TestDiyRatingRoster(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}, &types.RanksAverage{}, &types.Result{}, &types.ResultAttempt{}, &types.Competition{}, &types.Championship{}); err != nil {
		t.Fatal(err)
	}
	ids := []string{"2020NONE01"}
	var members []types.Person
	var singles []types.RanksSingle
	for i := 0; i < 125; i++ {
		id := fmt.Sprintf("2020ABC%c%02d", 'A'+i/99, i%99+1)
		ids = append(ids, id)
		members = append(members, types.Person{WcaID: id, Name: id, CountryID: "Test", SubID: 1})
		singles = append(singles, types.RanksSingle{PersonID: id, EventID: "333", Best: 500 + i, WorldRank: i + 1})
	}
	last := ids[len(ids)-1]
	for _, data := range []any{
		&members, &singles, &types.Country{ID: "Test", ISO2: "TC"},
		&types.RanksAverage{PersonID: last, EventID: "333fm", Best: 1967, WorldRank: 1},
		&types.Result{ID: 1, PersonID: last, CompetitionID: "Open", EventID: "333", Best: 624},
		&types.ResultAttempt{ResultID: 1, AttemptNumber: 1, Value: 624},
		&types.Competition{ID: "Open", Year: 2026, Month: 3, Day: 1},
	} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db, dbName: "wca_20261222"}
	ctx := context.Background()
	if rows, err := w.GetDiyRatingRoster(ctx, nil); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty roster = %+v, err = %v", rows, err)
	}
	// Simulate a sync immediately after reading the members. Both SQL batches
	// must finish against the original export, including the last player's history.
	if err := db.Callback().Row().After("gorm:row").Register("test:swap_roster_db", func(*gorm.DB) {
		w.dbMutex.Lock()
		w.db, w.dbName = nil, "wca_20261223"
		w.dbMutex.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := w.GetDiyRatingRoster(ctx, ids)
	if err != nil || len(rows) != len(ids) || w.currentDB() != nil {
		t.Fatalf("got %d rows, err = %v", len(rows), err)
	}
	if rows[0].Member.WcaID != ids[0] || rows[0].Input != nil {
		t.Fatalf("missing member = %+v", rows[0])
	}
	if rows[0].RatingTargets == nil || rows[0].RatingTargets.AsOf != "2026-12-22" || rows[0].RatingTargets.Events["333fm"]["average"].ByPoints[28] != 1967 {
		t.Fatalf("missing shared targets on first row: %+v", rows[0])
	}
	for i, row := range rows[1:] {
		if row.RatingTargets != nil {
			t.Fatalf("targets repeated on member %d", i+1)
		}
		if row.Member.WcaID != ids[i+1] || row.Member.Iso2 != "TC" || row.Input == nil {
			t.Fatalf("member %d = %+v", i, row)
		}
		pb := row.Input.Records["333"]["single"]
		if pb.Best != 500+i || pb.WorldBest != 500 || pb.WorldCount != 125 {
			t.Fatalf("PB %d = %+v", i, pb)
		}
	}
	input := rows[len(rows)-1].Input
	if input.CompetitionCount != 1 || len(input.Competitions) != 1 || len(input.Results) != 1 || !slices.Equal(input.Results[0].Attempts, []int64{624}) {
		t.Fatalf("last member's history = %+v", input)
	}
}
