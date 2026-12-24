package wca

import (
	"context"
	"slices"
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
		&[]types.ResultAttempt{
			{ResultID: 1, AttemptNumber: 2, Value: 1234, CreatedAt: time.Now(), UpdatedAt: time.Now()},
			{ResultID: 1, AttemptNumber: 3, Value: 1234, CreatedAt: time.Now(), UpdatedAt: time.Now()},
		},
		&[]types.Scramble{
			{CompetitionID: "a", EventID: "333", RoundTypeID: "f", GroupID: "B", ScrambleNum: 2, Scramble: "R2 F"},
			{CompetitionID: "a", EventID: "333", RoundTypeID: "f", GroupID: "A", ScrambleNum: 2, Scramble: "  U   F2 "},
			{CompetitionID: "a", EventID: "333", RoundTypeID: "f", GroupID: "A", ScrambleNum: 2, Scramble: "R", IsExtra: true},
			{CompetitionID: "a", EventID: "333", RoundTypeID: "1", GroupID: "A", ScrambleNum: 2, Scramble: "F"},
			{CompetitionID: "a", EventID: "333", RoundTypeID: "f", GroupID: "A", ScrambleNum: 1, Scramble: "R'"},
			{CompetitionID: "a", EventID: "333", RoundTypeID: "f", GroupID: "A", ScrambleNum: 3, Scramble: "L'"},
		},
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
	if p.Competitions != 1 || p.Podiums != 1 || p.Solved != 2 || p.PeerCount != 1 || p.Peers[0].Name != "Friend" || p.Peers[0].Competitions != 1 || r.Periods[1].Peers[0].Competitions != 2 {
		t.Fatal(r)
	}
	if len(r.Meets) != 2 || r.Meets["a"].Date != "2026-01-01" || p.RepeatPeers != 0 || r.Periods[1].RepeatPeers != 1 ||
		!slices.Equal(p.Peers[0].MeetIDs, []string{"a"}) || !slices.Equal(r.Periods[1].Peers[0].MeetIDs, []string{"b", "a"}) {
		t.Fatalf("shared competitions: %+v", r)
	}
	for _, window := range r.Periods {
		best := window.Events[0].Source
		if best == nil || best.ID != "a" || best.Round != "f" || best.Attempt != 2 || !slices.Equal(best.Scrambles, []types.SummaryScramble{
			{Group: "A", Moves: "U F2"}, {Group: "B", Moves: "R2 F"},
		}) {
			t.Fatalf("first matching attempt and ordinary sets: %+v", best)
		}
	}
	for _, date := range []string{"2026-12-24", "2026-12-25", "2027-01-05", "2027-03-10"} {
		d, _ := time.Parse(time.DateOnly, date)
		if got := get(d.Format("wca_20060102")).AsOf; got != min(date, "2027-01-05") {
			t.Fatalf("source %s: %s", date, got)
		}
	}
}

func TestPlayerSummaryInsights(t *testing.T) {
	rounds := []summaryRound{
		{CompetitionID: "past", CompetitionDay: 20231231, EventID: "333", Best: 1250, CityName: "A"},
		{CompetitionID: "past", CompetitionDay: 20231231, EventID: "333mbf", Best: 970162501, CityName: "A"},
		{ID: 1, CompetitionID: "first", CompetitionDay: 20251210, EventID: "333", Best: 1120, CityName: "A"},
		{ID: 2, CompetitionID: "first", CompetitionDay: 20251210, EventID: "333", Best: 1000, CityName: "A"},
		{ID: 3, CompetitionID: "first", CompetitionDay: 20251210, EventID: "333mbf", Best: 960162501, CityName: "A"},
		{ID: 4, CompetitionID: "next", CompetitionDay: 20260110, EventID: "333", Best: 1000, CityName: "B"},
		{ID: 5, CompetitionID: "last", CompetitionDay: 20260220, EventID: "222", Best: 250, CityName: "B"},
	}
	periods := summaryPeriods(2026, rounds, map[int64][]int64{1: {1120, -1}, 2: {1000}, 3: {960162501}, 4: {1000, -2}, 5: {250, 260, 270, 280}})
	y, tr := periods[0], periods[1]
	if tr.ActiveMonths != 3 || tr.LongestStreak != 3 || tr.StreakStart != "2025-12" || tr.StreakEnd != "2026-02" || tr.Calendar[23] != 1 || tr.Calendar[24] != 1 || y.LongestStreak != 2 {
		t.Fatalf("calendar and streak: %+v", tr)
	}
	if tr.MostSolved.ID != "last" || tr.MostSolved.Solved != 4 || tr.MostPBs.ID != "first" || tr.MostPBs.PBs != 3 || tr.MostEvents.Events != 2 || tr.CleanRounds != 3 || tr.NewCities != 1 || !slices.Equal(tr.Debuts, []string{"222"}) {
		t.Fatalf("highlights: %+v", tr)
	}
	if len(y.Gains) != 0 || !slices.Equal(tr.Gains, []types.SummaryGain{{EventID: "333", Before: 1250, Best: 1000, Percent: 20}}) {
		t.Fatalf("gains: %+v, %+v", y.Gains, tr.Gains)
	}
	e := tr.Events[1]
	if e.EventID != "333" || e.Source.ID != "first" || e.CleanRounds != 1 || !slices.Equal(e.History, []types.SummaryEventPoint{{Date: "2025-12-10", Best: 1000}, {Date: "2026-01-10", Best: 1000}}) {
		t.Fatalf("history: %+v", e)
	}
}
