package rating

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

// Identical vectors run against the TypeScript playerRating implementation.
func TestRatingParity(t *testing.T) {
	var cases []struct {
		Name   string
		AsOf   string `json:"as_of"`
		Input  types.DiyRatingInput
		Totals [3]float64
		Axes   []Axis
	}
	raw, err := os.ReadFile("testdata/" + Version + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	date := func(s string) time.Time {
		day, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return day
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			calendar := Calendar{}
			for _, c := range tc.Input.Competitions {
				calendar.Add(c.ID, date(c.StartDate), c.ChampionshipTypes)
			}
			r := Calculate(&tc.Input, calendar, Date(date(tc.AsOf)))
			for i, v := range []float64{r.Overall, r.GroupOverall, r.EventOverall} {
				if math.Abs(v-tc.Totals[i]) > 1e-10 || Score(v) != Score(tc.Totals[i]) {
					t.Errorf("total %d = %v, want %v", i, v, tc.Totals[i])
				}
			}
			axes := slices.Concat(r.Overview, r.Groups, r.Events)
			if len(axes) != 35 {
				t.Fatalf("axes = %d", len(axes))
			}
			axes = slices.DeleteFunc(axes, func(a Axis) bool { return a.Points == 0 && a.Score == 0 })
			if len(axes) != len(tc.Axes) {
				t.Fatalf("non-empty axes = %+v, want %+v", axes, tc.Axes)
			}
			for i, a := range axes {
				want := tc.Axes[i]
				if a.Key != want.Key || a.Score != want.Score || math.Abs(a.Points-want.Points) > 1e-10 {
					t.Errorf("got %+v, want %+v", a, want)
				}
			}
		})
	}
}

func TestRatingBoundaries(t *testing.T) {
	if Display(17.99999) != 1799 || Grade(17.99999) != "A" || Grade(18) != "A+" || Display(0) != 0 || Grade(0) != "" {
		t.Fatal("rounded points crossed a grade")
	}
	for i, limit := range limits {
		if percentile(limit*10, 100000) != 27-i || percentile(limit*10+1, 100000) != 26-i {
			t.Errorf("percentile ceiling %d", limit)
		}
	}
}

func TestRatingMissingRankOnlyInvalidatesAffectedGroups(t *testing.T) {
	input := types.DiyRatingInput{Records: map[string]map[string]types.DiyRatingPB{
		"333": {"single": {Best: 300, WorldRank: 1}},
		"222": {"single": {Best: 100}},
	}}
	report := Calculate(&input, nil, Date(time.Now()))
	points := make(map[string]float64)
	for _, group := range report.Groups {
		points[group.Key] = group.Points
	}
	if points["regular"] != 0 || points["short"] != 0 || points["cube3"] != 27 || report.GroupOverall != 3 {
		t.Fatalf("unexpected group scores for a PB without world rank: %+v", report.Groups)
	}
}
