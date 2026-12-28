package wca

import (
	"slices"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

func TestPublishedScrambles(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Competition{}, &types.RoundType{}, &types.Scramble{}); err != nil {
		t.Fatal(err)
	}
	for _, rows := range []any{
		&[]types.Competition{{ID: "Open2026", Name: "Test Open"}, {ID: "Other", Name: "Open", Cancelled: 1}},
		&[]types.RoundType{{ID: "f", Rank: 9}, {ID: "d", Rank: 1}},
		&[]types.Scramble{
			{CompetitionID: "Open2026", EventID: "555", RoundTypeID: "f", GroupID: "B", ScrambleNum: 1, Scramble: "U"},
			{CompetitionID: "Open2026", EventID: "555", RoundTypeID: "f", GroupID: "A", ScrambleNum: 1, Scramble: " Rw\n F' ", IsExtra: true},
			{CompetitionID: "Open2026", EventID: "555", RoundTypeID: "f", GroupID: "A", ScrambleNum: 1, Scramble: "D"},
			{CompetitionID: "Open2026", EventID: "555", RoundTypeID: "d", Scramble: "D2"},
			{CompetitionID: "Open2026", EventID: "333", RoundTypeID: "f", Scramble: "R"},
			{CompetitionID: "Other", EventID: "555", RoundTypeID: "f", Scramble: "L"},
		},
	} {
		if err := db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db}
	ctx := t.Context()
	for _, q := range []string{"open2026", "test op"} {
		options, err := w.SearchCompetitions(ctx, q)
		if err != nil || len(options) != 1 || options[0].ID != "Open2026" {
			t.Fatalf("%v %v", options, err)
		}
	}
	list, err := w.PublishedScrambles(ctx, "Open2026", "555", "")
	if err != nil || !slices.Equal(list.Rounds, []string{"d", "f"}) || len(list.Scrambles) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	set, err := w.PublishedScrambles(ctx, "Open2026", "555", "f")
	if err != nil || !slices.Equal(set.Scrambles, []PublishedScramble{{"A", 1, false, "D"}, {"A", 1, true, "Rw F'"}, {"B", 1, false, "U"}}) {
		t.Fatalf("%v %v", set, err)
	}
	empty, err := w.PublishedScrambles(ctx, "Open2026", "555", "2")
	if err != nil || empty.Scrambles == nil || len(empty.Scrambles) != 0 {
		t.Fatalf("%v %v", empty, err)
	}
}
