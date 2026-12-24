package wca

import (
	"context"
	"testing"
	"time"

	wca_model "github.com/guojia99/cubing-pro/src/internel/database/model/wca"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

func TestPlayerSummaryWindows(t *testing.T) {
	lat, lng := 23000000, 113000000
	rounds := []summaryRound{
		{CompetitionID: "pre", CompetitionDay: 20161231, EventID: "333", Best: 1000},
		{CompetitionID: "ten", CompetitionDay: 20170101, EventID: "333", Best: 1150, CityName: "A"},
		{CompetitionID: "five", CompetitionDay: 20220101, EventID: "333", Best: 1000, CityName: "A"},
		{CompetitionID: "three", CompetitionDay: 20240101, EventID: "333", Best: 1050, CityName: "Guangzhou, Guangdong Province", CountryID: "China"},
		{ID: 1, CompetitionID: "now", CompetitionDay: 20260201, EventID: "333", Best: 1000, Average: 1200, CityName: "Guangzhou, Guangdong", CountryID: "China", Lat: &lat, Lng: &lng},
		{ID: 2, CompetitionID: "now", CompetitionDay: 20260201, EventID: "333", Best: 900, Average: 1100, IsFinal: true, Pos: 2},
		{ID: 3, CompetitionID: "multi", CompetitionDay: 20261231, EventID: "333fm", Best: -1, CityName: "Multiple Cities", IsFinal: true, Pos: 1},
		{CompetitionID: "future", CompetitionDay: 20270101, EventID: "333", Best: 850},
	}
	periods := summaryPeriods(2026, rounds, map[int64][]int64{1: {1000, 0, -2, -1}, 2: {900}, 3: {-1}})
	for i, p := range periods {
		if p.Competitions != i+2 || p.PBs != 3 || p.SinglePBs != 1 || p.AveragePBs != 2 || p.Podiums != 1 || p.Medals[1] != 1 {
			t.Fatalf("period %d: %+v", i, p)
		}
		if p.Solved != 2 || p.Attempts != 4 || p.DNF != 2 || p.DNS != 1 || p.SuccessRate != 50 || p.Events[0].Best != 900 {
			t.Fatalf("attempts: %+v", p)
		}
	}
	y, tr := periods[0], periods[1]
	if len(y.Trend) != 12 || y.Trend[1].Competitions != 1 || y.Trend[1].PBs != 3 || y.Trend[0].Solved != 0 || y.Last.Date != "2026-12-31" {
		t.Fatalf("year: %+v", y)
	}
	if len(tr.Trend) != 3 || tr.CityCount != 1 || tr.MultiCity != 1 || tr.Cities[0].Competitions != 2 || tr.Cities[0].Lng != 113 || !tr.Cities[0].Located {
		t.Fatalf("cities: %+v", tr)
	}
	if len(y.Peaks) != 2 || y.Peaks[0].Label != "2" || y.Peaks[1].Label != "12" || len(tr.Peaks) != 1 || tr.Peaks[0].Label != "2026" {
		t.Fatalf("peak competition periods: %v %v", y.Peaks, tr.Peaks)
	}
	if tr.TopCity == nil || tr.TopCity.Competitions != 2 || y.TopPBEvent == nil || y.TopPBEvent.EventID != "333" || y.TopPBEvent.PBs != 3 {
		t.Fatalf("highlights: %v %v", tr.TopCity, y.TopPBEvent)
	}
	if empty := summaryPeriods(2020, nil, nil)[0]; len(empty.Peaks) > 0 || empty.TopCity != nil || empty.TopPBEvent != nil || empty.SuccessRate != 0 || empty.Competitions != 0 || len(empty.Events) != 0 {
		t.Fatal(empty)
	}
}

func TestPlayerSummaryArchive(t *testing.T) {
	db, store := testutil.OpenMySQL(t), testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Competition{}, &types.RoundType{}, &types.Result{}, &types.ResultAttempt{}, &types.Scramble{}); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoMigrate(&wca_model.PlayerSummary{}); err != nil {
		t.Fatal(err)
	}
	const a, b = "2018GUOZ01", "2020ABCD01"
	for _, v := range []any{
		&[]types.Person{{WcaID: a, SubID: 1, Name: "Player"}, {WcaID: b, SubID: 1, Name: "Friend"}},
		&[]types.Competition{{ID: "a", Year: 2025, Month: 12, Day: 31, EndYear: 2026, EndMonth: 1, EndDay: 1}, {ID: "b", Year: 2024, Month: 1, Day: 2}, {ID: "x", Year: 2026, Month: 2, Day: 1, Cancelled: 1}},
		&types.RoundType{ID: "f", Rank: 99, Final: true},
		&[]types.Result{
			{ID: 1, CompetitionID: "a", PersonID: a, RoundTypeID: "f", EventID: "333", Best: 1234, Pos: 1},
			{ID: 2, CompetitionID: "a", PersonID: b, RoundTypeID: "f", EventID: "333"},
			{ID: 3, CompetitionID: "a", PersonID: b, RoundTypeID: "f", EventID: "222"},
			{ID: 4, CompetitionID: "b", PersonID: a, RoundTypeID: "f", EventID: "333"},
			{ID: 5, CompetitionID: "b", PersonID: b, RoundTypeID: "f", EventID: "222"},
			{ID: 6, CompetitionID: "x", PersonID: a, RoundTypeID: "f", EventID: "333"},
		},
		&types.ResultAttempt{ResultID: 1, AttemptNumber: 1, Value: 1234, CreatedAt: time.Now(), UpdatedAt: time.Now()},
	} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	get := func(source string) *types.PlayerSummary {
		w := &wca{db: db, dbName: source}
		r, err := w.GetPlayerSummary(context.Background(), store, a, 2026)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := get("wca_20261224")
	p := r.Periods[0]
	if p.Competitions != 1 || p.Podiums != 1 || p.Solved != 1 || p.PeerCount != 1 || p.Peers[0].Name != "Friend" || p.Peers[0].Competitions != 1 || r.Periods[1].Peers[0].Competitions != 2 {
		t.Fatal(r)
	}
	for _, date := range []string{"2026-12-24", "2026-12-25", "2027-01-05", "2027-03-10"} {
		d, _ := time.Parse(time.DateOnly, date)
		if got := get(d.Format("wca_20060102")).AsOf; got != min(date, "2027-01-05") {
			t.Fatalf("source %s: %s", date, got)
		}
	}
}
