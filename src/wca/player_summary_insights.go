package wca

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

func (w *summaryWindow) finishMeet() {
	if w.meet.ID == "" {
		return
	}
	if w.MostEvents.ID == "" || w.meet.Events > w.MostEvents.Events {
		w.MostEvents = w.meet
	}
	if w.MostSolved.ID == "" || w.meet.Solved > w.MostSolved.Solved {
		w.MostSolved = w.meet
	}
	if w.MostPBs.ID == "" || w.meet.PBs > w.MostPBs.PBs {
		w.MostPBs = w.meet
	}
	clear(w.entered)
	clear(w.recorded)
}

func (w summaryWindow) finishInsights() {
	start := time.Date(w.StartYear, 1, 1, 0, 0, 0, 0, time.UTC)
	run := 0
	for i, n := range w.Calendar {
		if n == 0 {
			run = 0
			continue
		}
		w.ActiveMonths++
		run++
		if run > w.LongestStreak {
			w.LongestStreak = run
			w.StreakStart = start.AddDate(0, i-run+1, 0).Format("2006-01")
			w.StreakEnd = start.AddDate(0, i, 0).Format("2006-01")
		}
	}
	for _, e := range w.Events {
		// Multi-blind is a packed score, not a duration. A percentage on that
		// integer would have no meaning. FMC singles are whole move counts.
		if e.EventID == "333mbf" || e.EventID == "333mbo" || e.Best <= 0 || e.Best >= e.PreviousBest {
			continue
		}
		percent := math.Round(1000*float64(e.PreviousBest-e.Best)/float64(e.PreviousBest)) / 10
		w.Gains = append(w.Gains, types.SummaryGain{EventID: e.EventID, Before: e.PreviousBest, Best: e.Best, Percent: percent})
	}
	slices.SortFunc(w.Gains, func(a, b types.SummaryGain) int {
		return cmp.Or(cmp.Compare(b.Percent, a.Percent), cmp.Compare(a.EventID, b.EventID))
	})
}

// The WCA results export gives us an attempt number but no personal group
// assignment. Return every regular group, never infer a group from ranking.
func summaryScrambles(db *gorm.DB, periods []types.SummaryPeriod) error {
	type key struct {
		comp, event, round string
		attempt            int
	}
	sources := make(map[key][]*types.SummaryBest)
	var keys [][]any
	for _, p := range periods {
		for _, e := range p.Events {
			b := e.Source
			if b == nil || b.Attempt <= 0 {
				continue
			}
			k := key{b.ID, e.EventID, b.Round, b.Attempt}
			if len(sources[k]) == 0 {
				keys = append(keys, []any{k.comp, k.event, k.round, k.attempt})
			}
			sources[k] = append(sources[k], b)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	var rows []types.Scramble
	err := db.Where("is_extra = 0 AND (competition_id,event_id,round_type_id,scramble_num) IN ?", keys).
		Order("group_id, id").Find(&rows).Error
	if err != nil {
		return err
	}
	for _, r := range rows {
		moves := strings.TrimSpace(r.Scramble)
		if r.EventID == "333mbf" || r.EventID == "333mbo" {
			// A multi-blind attempt has one scramble per cube. The cover
			// depicts the first cube and labels it as such.
			moves, _, _ = strings.Cut(moves, "\n")
		}
		if moves == "" {
			continue
		}
		for _, b := range sources[key{r.CompetitionID, r.EventID, r.RoundTypeID, int(r.ScrambleNum)}] {
			b.Scrambles = append(b.Scrambles, types.SummaryScramble{Group: r.GroupID, Moves: strings.Join(strings.Fields(moves), " ")})
		}
	}
	return nil
}
