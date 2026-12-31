package wca

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	wca_model "github.com/guojia99/cubing-pro/src/internel/database/model/wca"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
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
	if len(periods) != 5 {
		t.Fatalf("expected four fixed periods and a career, got %d", len(periods))
	}
	career := periods[4]
	if !career.Career || career.Years != 11 || career.StartYear != 2016 || career.Competitions != 6 || career.PBs != 4 ||
		career.First.ID != "pre" || career.Last.ID != "multi" || len(career.Calendar) != 132 || len(career.Trend) != 11 ||
		!slices.Equal(career.TimelineIDs, []string{"ten", "five", "three", "now"}) {
		t.Fatalf("career: %+v", career)
	}
	for i, p := range periods[:4] {
		if p.Career || p.Competitions != i+2 || p.PBs != 3 || p.SinglePBs != 1 || p.AveragePBs != 2 || p.Podiums != 1 || p.Medals[1] != 1 {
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

func TestPlayerSummaryTimeline(t *testing.T) {
	var rounds []summaryRound
	for i := range 22 {
		day := time.Date(2024, 2, 21+i, 0, 0, 0, 0, time.UTC)
		for _, suffix := range []string{"a", "a", "b"} { // multiple rounds, two meets per day
			rounds = append(rounds, summaryRound{CompetitionID: day.Format(time.DateOnly) + suffix, CompetitionDay: 20240000 + int(day.Month())*100 + day.Day(), EventID: "333"})
		}
	}
	periods := summaryPeriods(2024, rounds, nil)
	p, career := periods[0], periods[4]
	if p.Career || !career.Career || career.Years != 1 || len(career.Trend) != 12 || len(career.Calendar) != 12 ||
		p.First.ID != "2024-02-21a" || p.Last.ID != "2024-03-13b" || p.ElapsedDays != 21 || len(p.TimelineIDs) != 5 ||
		!slices.Equal(p.TimelineIDs, career.TimelineIDs) || !slices.Equal(p.TimelineIDs, summaryPeriods(2024, rounds, nil)[0].TimelineIDs) {
		t.Fatalf("timeline: %+v", p)
	}
	for i, id := range p.TimelineIDs {
		if id < rounds[3*(1+4*i)].CompetitionID || id >= rounds[3*(5+4*i)].CompetitionID {
			t.Errorf("sample outside segment %d: %v", i, p.TimelineIDs)
		}
	}
	for _, n := range []int{0, 1, 3, 4} {
		if got := summaryPeriods(2024, rounds[:n], nil)[4]; got.TimelineIDs == nil || len(got.TimelineIDs) != 0 || got.ElapsedDays != n/4 {
			t.Fatalf("short timeline for %d rounds: %+v", n, got)
		}
	}
	if before := summaryPeriods(2023, rounds, nil)[4]; before.StartYear != 2023 || before.Competitions > 0 || len(before.TimelineIDs) > 0 {
		t.Fatalf("before debut: %+v", before)
	}
}

func TestPlayerSummaryHiddenBeforeCache(t *testing.T) {
	w := &wca{}
	for _, id := range []string{restrictedPlayerID, " " + strings.ToLower(restrictedPlayerID) + " "} {
		report, err := w.GetPlayerSummary(context.Background(), nil, id, 2026)
		if report != nil || !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatal("expected not found before database access")
		}
	}
}

func TestPlayerSummaryBestRanks(t *testing.T) {
	rows := []summaryRankSnapshot{
		{StaticWithTimerRank: types.StaticWithTimerRank{Year: 2025, Month: 12, EventID: "222", Single: 111, SingleCountryRank: 1}},
		{StaticWithTimerRank: types.StaticWithTimerRank{Year: 2026, Month: 1, Week: 5, EventID: "222", Single: 111, Average: 200,
			SingleCountryRank: 3, SingleContinentRank: 23, SingleWorldRank: 91, AvgCountryRank: 4, AvgContinentRank: 12, AvgWorldRank: 85}, ContinentID: "_Asia"},
		{StaticWithTimerRank: types.StaticWithTimerRank{Year: 2026, Month: 1, Week: 2, EventID: "222", Single: 111, SingleCountryRank: 1}},
		{StaticWithTimerRank: types.StaticWithTimerRank{Year: 2026, Month: 2, EventID: "333", Single: 678, SingleCountryRank: 3,
			SingleWorldRank: 70, Average: -1, AvgCountryRank: 1, AvgContinentRank: 1, AvgWorldRank: 1}},
		{StaticWithTimerRank: types.StaticWithTimerRank{Year: 2026, Month: 3, EventID: "444", Single: 0, SingleCountryRank: 1, Average: 2200, AvgWorldRank: -1}},
		{StaticWithTimerRank: types.StaticWithTimerRank{Year: 2027, Month: 1, EventID: "333", Single: 345, SingleWorldRank: 1}},
	}
	want := []types.SummaryRank{
		{Scope: "NR", Rank: 3, EventID: "222", Kind: "single", Best: 111, Month: "2026-01"},
		{Scope: "ASR", Rank: 12, EventID: "222", Kind: "average", Best: 200, Month: "2026-01"},
		{Scope: "WR", Rank: 70, EventID: "333", Kind: "single", Best: 678, Month: "2026-02"},
	}
	if got := bestRanksForPeriod(rows, 2026, 2026); !slices.Equal(got, want) {
		t.Fatalf("independent ranks, dates, invalid scores or ties: %+v", got)
	}
	if got := bestRanksForPeriod(rows, 2024, 2025); len(got) != 1 || got[0].Rank != 1 || got[0].Scope != "NR" {
		t.Fatalf("partial rankings: %+v", got)
	}
	if got := bestRanksForPeriod(rows, 2024, 2024); got == nil || len(got) != 0 {
		t.Fatalf("missing history: %+v", got)
	}
	rows[1].ContinentID = "_Europe"
	if got := bestRanksForPeriod(rows, 2026, 2026); got[1].Scope != "ER" {
		t.Fatalf("non-Asian continental rank: %+v", got)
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
		&[]types.Competition{{ID: "a", Year: 2025, Month: 12, Day: 31, EndYear: 2026, EndMonth: 1, EndDay: 1}, {ID: "b", Year: 2024, Month: 1, Day: 2}, {ID: "x", Year: 2026, Month: 2, Day: 1, Cancelled: 1}, {ID: "early", Year: 2015, Month: 2, Day: 3}},
		&types.RoundType{ID: "f", Rank: 99, Final: true},
		&[]types.Result{
			{ID: 1, CompetitionID: "a", PersonID: a, RoundTypeID: "f", EventID: "333", Best: 1234, Pos: 1},
			{ID: 2, CompetitionID: "a", PersonID: b, RoundTypeID: "f", EventID: "333"},
			{ID: 3, CompetitionID: "a", PersonID: b, RoundTypeID: "f", EventID: "222"},
			{ID: 4, CompetitionID: "b", PersonID: a, RoundTypeID: "f", EventID: "333"},
			{ID: 5, CompetitionID: "b", PersonID: b, RoundTypeID: "f", EventID: "222"},
			{ID: 6, CompetitionID: "x", PersonID: a, RoundTypeID: "f", EventID: "333"},
			{ID: 7, CompetitionID: "early", PersonID: a, RoundTypeID: "f", EventID: "444", Best: 4500},
			{ID: 8, CompetitionID: "early", PersonID: b, RoundTypeID: "f", EventID: "333"},
			{ID: 9, CompetitionID: "a", PersonID: restrictedPlayerID, RoundTypeID: "f", EventID: "333"},
			{ID: 10, CompetitionID: "b", PersonID: restrictedPlayerID, RoundTypeID: "f", EventID: "333"},
		},
		&[]types.ResultAttempt{
			{ResultID: 1, AttemptNumber: 2, Value: 1234, CreatedAt: time.Now(), UpdatedAt: time.Now()},
			{ResultID: 1, AttemptNumber: 3, Value: 1234, CreatedAt: time.Now(), UpdatedAt: time.Now()},
			{ResultID: 7, AttemptNumber: 1, Value: 4500, CreatedAt: time.Now(), UpdatedAt: time.Now()},
		},
		&[]types.Scramble{
			{CompetitionID: "early", EventID: "444", RoundTypeID: "f", GroupID: "A", ScrambleNum: 1, Scramble: "Rw2"},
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
	if got := get("wca_20261224").Periods[0]; len(got.BestRanks) != 0 || got.Competitions != 1 {
		t.Fatalf("missing rank table must not prevent a recap: %+v", got)
	}
	if err := db.AutoMigrate(&types.StaticWithTimerRank{}, &types.Country{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&types.Country{ID: "China", ContinentID: "_Asia"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]types.StaticWithTimerRank{
		{WcaID: b, Year: 2026, Month: 1, EventID: "333", Single: 123, SingleWorldRank: 1},
		{WcaID: a, Year: 2027, Month: 1, EventID: "333", Single: 456, SingleCountryRank: 1},
		{WcaID: a, Year: 2026, Month: 3, EventID: "333", Country: "China", Single: 1234, SingleCountryRank: 30, SingleContinentRank: 90, SingleWorldRank: 120},
		{WcaID: a, Year: 2025, Month: 12, EventID: "444", Single: 4500, SingleCountryRank: 7},
	}).Error; err != nil {
		t.Fatal(err)
	}
	r := get("wca_20261224")
	p := r.Periods[0]
	if len(p.BestRanks) != 3 || p.BestRanks[0].Rank != 30 || p.BestRanks[1].Scope != "ASR" || p.BestRanks[2].Rank != 120 ||
		r.Periods[1].BestRanks[0].Rank != 7 || !slices.Equal(get("wca_20261224").Periods[0].BestRanks, p.BestRanks) {
		t.Fatalf("rank source, period or cache: %+v", p.BestRanks)
	}
	if p.Competitions != 1 || p.Podiums != 1 || p.Solved != 2 || p.PeerCount != 1 || p.Peers[0].Name != "Friend" || p.Peers[0].Competitions != 1 || r.Periods[1].Peers[0].Competitions != 2 {
		t.Fatal(r)
	}
	if len(r.Meets) != 3 || r.Meets["a"].Date != "2026-01-01" || p.RepeatPeers != 0 || r.Periods[1].RepeatPeers != 1 ||
		p.NewPeers != 0 || p.ReturningPeers != 1 || r.Periods[4].NewPeers != 1 || r.Periods[4].ReturningPeers != 0 ||
		!slices.Equal(p.Peers[0].MeetIDs, []string{"a"}) || !slices.Equal(r.Periods[1].Peers[0].MeetIDs, []string{"b", "a"}) {
		t.Fatalf("shared competitions: %+v", r)
	}
	career := r.Periods[4]
	if career.Solved != 3 || r.Periods[3].Solved != 2 || career.Years != 12 || !career.Career ||
		!slices.Equal(career.Peers[0].MeetIDs, []string{"early", "b", "a"}) || !slices.Equal(career.TimelineIDs, []string{"b"}) ||
		career.Events[1].Source.Scrambles[0].Moves != "Rw2" || r.Meets["early"].Date != "2015-02-03" {
		t.Fatalf("missing early results, scrambles or peers: %+v", career)
	}
	for _, window := range r.Periods {
		if window.PeerCount != 1 || len(window.Peers) != 1 || window.Peers[0].WcaID != b || window.NewPeers+window.ReturningPeers != 1 {
			t.Fatal("unexpected peers or totals")
		}
		best := window.Events[0].Source
		if best == nil || best.ID != "a" || best.Round != "f" || best.Attempt != 2 || !slices.Equal(best.Scrambles, []types.SummaryScramble{
			{Group: "A", Moves: "U F2"}, {Group: "B", Moves: "R2 F"},
		}) {
			t.Fatalf("first matching attempt and ordinary sets: %+v", best)
		}
	}
	cache := store.Model(&wca_model.PlayerSummary{}).Where("wca_id = ? AND year = ?", a, 2026).Session(&gorm.Session{})
	for _, test := range []struct{ source, want string }{
		{"2026-12-24", "2026-12-24"}, {"2026-12-23", "2026-12-24"},
		{"2026-12-25", "2026-12-25"}, {"2026-12-24", "2026-12-25"},
		{"2027-01-05", "2027-01-05"}, {"2027-03-10", "2027-01-05"},
	} {
		d, _ := time.Parse(time.DateOnly, test.source)
		if got := get(d.Format("wca_20060102")).AsOf; got != test.want {
			t.Errorf("source %s: got %s, want %s", test.source, got, test.want)
		}
		var saved wca_model.PlayerSummary
		want, _ := time.Parse(time.DateOnly, test.want)
		if err := cache.Take(&saved).Error; err != nil || saved.Source != want.Format("wca_20060102") {
			t.Errorf("stored source after %s: %s (%v)", test.source, saved.Source, err)
		}
	}
	if err := cache.Update("payload", []byte(`{}`)).Error; err != nil {
		t.Fatal(err)
	}
	if repaired := get("wca_20270310"); repaired.WcaID != a || len(repaired.Periods) != 5 {
		t.Error("invalid archive was not rebuilt")
	}
	if err := cache.Update("version", summaryVersion+1).Error; err != nil {
		t.Fatal(err)
	}
	if got := get("wca_20270311").AsOf; got != "2027-03-11" {
		t.Errorf("incompatible archive reused: %s", got)
	}
	var saved wca_model.PlayerSummary
	if err := cache.Take(&saved).Error; err != nil || saved.Version != summaryVersion+1 {
		t.Errorf("newer schema overwritten: %d (%v)", saved.Version, err)
	}
}

func TestPlayerSummaryIncompleteLists(t *testing.T) {
	r := types.PlayerSummary{WcaID: "2020ABCD01", Year: 2026, FirstYear: 2026, Meets: map[string]types.SummaryCompetition{}}
	rounds := []summaryRound{{CompetitionID: "A", CompetitionDay: 20260201, EventID: "333", Best: 1234}}
	for field, omit := range map[string]func(*types.SummaryPeriod){
		"average_history": func(p *types.SummaryPeriod) { p.Events[0].AverageHistory = nil },
		"scrambles":       func(p *types.SummaryPeriod) { p.Events[0].Source.Scrambles = nil },
		"average_gains":   func(p *types.SummaryPeriod) { p.AverageGains = nil },
		"best_ranks":      func(p *types.SummaryPeriod) { p.BestRanks = nil },
	} {
		r.Periods = summaryPeriods(r.Year, rounds, nil)
		if !validSummary(&r, r.WcaID, r.Year) {
			t.Fatal("empty lists must be valid")
		}
		omit(&r.Periods[0])
		if validSummary(&r, r.WcaID, r.Year) {
			t.Errorf("missing %s accepted", field)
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
	if e.EventID != "333" || e.Source.ID != "first" || e.CleanRounds != 1 || !slices.Equal(e.History, []types.SummaryEventPoint{{MeetID: "first", Date: "2025-12-10", Best: 1000}, {MeetID: "next", Date: "2026-01-10", Best: 1000}}) {
		t.Fatalf("history: %+v", e)
	}
}

func TestPlayerSummaryGainOrder(t *testing.T) {
	rounds := []summaryRound{
		{CompetitionID: "old", CompetitionDay: 20250101, EventID: "444", Best: 5000, Average: 6000},
		{CompetitionID: "old", CompetitionDay: 20250101, EventID: "555", Best: 10000, Average: 12000},
		{CompetitionID: "new", CompetitionDay: 20260101, EventID: "444", Best: 4272, Average: 5126},
		{CompetitionID: "new", CompetitionDay: 20260101, EventID: "555", Best: 8540, Average: 10248},
	}
	p := summaryPeriods(2026, rounds, nil)[0]
	for _, gains := range [][]types.SummaryGain{p.Gains, p.AverageGains} {
		if len(gains) != 2 || gains[0].Percent != gains[1].Percent || gains[0].EventID != "555" {
			t.Errorf("expected larger improvement first before rounding: %+v", gains)
		}
	}
}

func TestPlayerSummaryOfficialAverages(t *testing.T) {
	rounds := []summaryRound{
		{CompetitionID: "old", CompetitionDay: 20250201, EventID: "333", Best: 900, Average: 1250},
		{ID: 1, CompetitionID: "A", CompetitionDay: 20260201, EventID: "333", Best: 950, Average: 1000},
		{ID: 2, CompetitionID: "A", CompetitionDay: 20260201, EventID: "333", Best: 850, Average: 1050, IsFinal: true, Pos: 5},
		{ID: 3, CompetitionID: "B", CompetitionDay: 20260201, EventID: "333", Best: 800, Average: -1, IsFinal: true, Pos: 8},
		{ID: 4, CompetitionID: "C", CompetitionDay: 20260202, EventID: "333", Best: 800, Average: 1000, IsFinal: true, Pos: 3},
		{ID: 5, CompetitionID: "D", CompetitionDay: 20260203, EventID: "333", Best: 1000, Average: 1051, IsFinal: true, Pos: 3},
		{ID: 6, CompetitionID: "E", CompetitionDay: 20260204, EventID: "333", Best: -1, Average: 0, IsFinal: true, Pos: 1},
	}
	periods := summaryPeriods(2026, rounds, map[int64][]int64{1: {950, -1, -2}, 2: {850}, 3: {800}, 6: {-1}})
	p := periods[0]
	e := p.Events[0]
	if e.PreviousAverage != 1250 || e.Average != 1000 || e.AverageMeetID != "A" || e.Source.ID != "B" || e.SinglePBs != 2 || e.AveragePBs != 1 || e.Attempts != 5 || e.SuccessRate != 60 ||
		len(e.History) != 4 || e.History[0].Best != 850 || e.History[1].MeetID != "B" || len(e.AverageHistory) != 3 || e.AverageHistory[0].Best != 1000 || e.AverageHistory[1].MeetID != "C" {
		t.Fatalf("independent per-meet scores: %+v", e)
	}
	if !slices.Equal(p.AverageGains, []types.SummaryGain{{EventID: "333", Before: 1250, Best: 1000, Percent: 20}}) || len(p.Gains) != 1 || p.Gains[0].Percent != 11.1 ||
		p.LongestAverage == nil || p.LongestAverage.Days != 365 || p.LongestAverage.Before != 1250 || p.LongestSingle.Days != 365 || p.LongestSingle.Best != 850 {
		t.Fatalf("independent records: %+v", p)
	}
	if !slices.Equal(p.Consistency, []types.SummaryConsistency{{EventID: "333", Best: 1000, Median: 1025, Rounds: 4, NearBest: 3, Percent: 75}}) ||
		!slices.Equal(p.Placements, []types.SummaryPlacement{{EventID: "333", MeetID: "C", Place: 3, Finals: 4, Podiums: 2}}) || p.TopTen != 4 {
		t.Fatalf("5%% boundary, ties or invalid finals: %+v", p)
	}
	b := p.Trend[1]
	if b.Rounds != 6 || b.Finals != 5 || b.Podiums != 2 || b.AveragePBs != 1 || b.SinglePBs != 2 || p.DoublePBs != 0 || p.PBMeets != 2 || p.PBStreak != 2 || p.PBStreakEnd != "2026-02-01" {
		t.Fatalf("meet and round counts: %+v", p)
	}
	for _, w := range periods[1:] {
		if !w.AverageGains[0].FromFirst || w.AverageGains[0].Before != 1250 || w.DoublePBs != 1 || w.PBStreak != 3 || w.PBStreakStart != "2025-02-01" {
			t.Fatalf("first-round baseline: %+v", w)
		}
	}
}

func TestPlayerSummaryNewAverage(t *testing.T) {
	rounds := []summaryRound{
		{CompetitionID: "past", CompetitionDay: 20221230, EventID: "333fm", Best: 25, Average: -1},
		{CompetitionID: "debut", CompetitionDay: 20260101, EventID: "333fm", Best: 26, Average: 3000},
		{CompetitionID: "debut", CompetitionDay: 20260101, EventID: "333fm", Best: 25, Average: 2833},
		{CompetitionID: "tie", CompetitionDay: 20260105, EventID: "333fm", Best: 25, Average: 2833},
		{CompetitionID: "solo", CompetitionDay: 20260108, EventID: "333mbf", Best: 970162501},
		{CompetitionID: "solo", CompetitionDay: 20260108, EventID: "333mbf", Best: 960162501},
	}
	p := summaryPeriods(2026, rounds, nil)[0]
	if len(p.Gains) != 0 || !slices.Equal(p.AverageGains, []types.SummaryGain{{EventID: "333fm", Before: 3000, Best: 2833, FromFirst: true, Percent: 5.6}}) ||
		p.LongestAverage != nil || p.AveragePBs != 2 || p.PBStreak != 1 || p.PBMeets != 2 || len(p.Consistency) != 1 || p.Consistency[0].Median != 2833 || p.Consistency[0].Percent != 66.7 {
		t.Fatalf("new average and multi-blind: %+v", p)
	}
}

func TestPlayerSummaryNearPBs(t *testing.T) {
	rows := []summaryRound{
		{CompetitionID: "pre", CompetitionDay: 20250101, EventID: "333", Best: 800, Average: 1000},
		{CompetitionID: "pre", CompetitionDay: 20250101, EventID: "333fm", Best: 25, Average: 3000},
		{CompetitionID: "pre", CompetitionDay: 20250101, EventID: "333mbf", Best: 960162501},
		{CompetitionID: "A", CompetitionDay: 20260101, EventID: "333", Best: 800, Average: 1051},
		{CompetitionID: "A", CompetitionDay: 20260101, EventID: "333fm", Best: 26, Average: 3100},
		{CompetitionID: "A", CompetitionDay: 20260101, EventID: "333mbf", Best: 960162501},
		{CompetitionID: "B", CompetitionDay: 20260102, EventID: "333", Best: 810, Average: 1050},
		{CompetitionID: "B", CompetitionDay: 20260102, EventID: "333fm", Best: 24, Average: -1},
	}
	if list := summaryPeriods(2026, rows[:6], nil)[0].NearPBs; len(list) != 3 || list[2].EventID != "333fm" || list[2].Gap != 1 {
		t.Fatalf("threshold or multi-blind: %+v", list)
	}
	periods := summaryPeriods(2026, rows, nil)
	want := []types.SummaryNearPB{
		{EventID: "333", Kind: "single", MeetID: "A", Before: 800, Best: 800},
		{EventID: "333fm", Kind: "average", MeetID: "A", Before: 3000, Best: 3100, Gap: 100},
		{EventID: "333", Kind: "average", MeetID: "B", Before: 1000, Best: 1050, Gap: 50},
	}
	if !slices.Equal(periods[0].NearPBs, want) || len(periods[0].Gains) != 1 || len(periods[4].NearPBs) != 0 {
		t.Fatalf("ties, subsequent improvements or missing baseline: %+v", periods[0].NearPBs)
	}
}
