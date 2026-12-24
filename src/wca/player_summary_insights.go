package wca

import (
	"cmp"
	"math"
	"math/rand/v2"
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
	if w.meet.PBs == 0 {
		w.pbRun = 0
	} else {
		if w.pbRun == 0 {
			w.pbStart = w.meet.Date
		}
		w.PBMeets++
		w.pbRun++
		if w.pbRun > w.PBStreak {
			w.PBStreak, w.PBStreakStart, w.PBStreakEnd = w.pbRun, w.pbStart, w.meet.Date
		}
	}
	clear(w.entered)
}

func brokenRecord(id string, prior summaryPB, value int, date string) *types.SummaryRecord {
	// The old record may predate the window. Only its replacement must be in it.
	if prior.value <= 0 || prior.date >= date {
		return nil
	}
	start, err1 := time.Parse(time.DateOnly, prior.date)
	end, err2 := time.Parse(time.DateOnly, date)
	if err1 != nil || err2 != nil {
		return nil
	}
	return &types.SummaryRecord{EventID: id, Before: prior.value, Best: value, Start: prior.date, End: date,
		Days: int(end.Sub(start) / (24 * time.Hour))}
}

func (w *summaryWindow) addFinal(r summaryRound, point *types.SummaryBucket) {
	if r.Best <= 0 || r.Pos < 1 {
		return
	}
	f := w.finals[r.EventID]
	if f == nil {
		f = &types.SummaryPlacement{EventID: r.EventID}
		w.finals[r.EventID] = f
	}
	f.Finals++
	if f.Place == 0 || r.Pos < f.Place {
		f.Place, f.MeetID = r.Pos, r.CompetitionID
	}
	if r.Pos <= 10 {
		w.TopTen++
	}
	if r.Pos <= 3 {
		w.Medals[r.Pos-1]++
		w.Podiums++
		point.Podiums++
		f.Podiums++
	}
}

// Sample once per segment so that a busy season can't crowd out the rest of
// the timeline. Seeding from the endpoints keeps replays and exports in sync.
func (w summaryWindow) finishTimeline() {
	w.TimelineIDs = []string{}
	if len(w.dates) < 2 {
		return
	}
	first, _ := time.Parse(time.DateOnly, w.First.Date)
	last, _ := time.Parse(time.DateOnly, w.Last.Date)
	w.ElapsedDays = int(last.Sub(first) / (24 * time.Hour))
	middle := w.dates[1 : len(w.dates)-1]
	n := min(5, len(middle))
	rng := rand.New(rand.NewPCG(uint64(first.Unix()), uint64(last.Unix())))
	for i := range n {
		lo, hi := i*len(middle)/n, (i+1)*len(middle)/n
		w.TimelineIDs = append(w.TimelineIDs, middle[lo+rng.IntN(hi-lo)])
	}
}

func (w summaryWindow) finishInsights() {
	w.finishTimeline()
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
	for i := range w.Events {
		e := &w.Events[i]
		if e.Attempts > 0 {
			e.SuccessRate = math.Round(1000*float64(e.Solved)/float64(e.Attempts)) / 10
		}
		if f := w.finals[e.EventID]; f != nil {
			w.Placements = append(w.Placements, *f)
		}
		// Multi-blind uses packed scores, so ratios would be meaningless.
		if e.EventID == "333mbf" || e.EventID == "333mbo" {
			continue
		}
		w.Gains = appendGain(w.Gains, e.EventID, e.PreviousBest, e.FirstSingle, e.Best)
		w.AverageGains = appendGain(w.AverageGains, e.EventID, e.PreviousAverage, e.FirstAverage, e.Average)
		if e.Source != nil {
			w.addNearPB(e.EventID, "single", e.Source.ID, e.PreviousBest, e.Best)
		}
		w.addNearPB(e.EventID, "average", e.AverageMeetID, e.PreviousAverage, e.Average)
		if scores := w.averages[e.EventID]; len(scores) >= 3 {
			w.Consistency = append(w.Consistency, averageConsistency(e.EventID, scores))
		}
	}
	compareGain := func(a, b types.SummaryGain) int {
		return cmp.Or(cmp.Compare(int64(a.Best)*int64(b.Before), int64(b.Best)*int64(a.Before)),
			cmp.Compare(a.EventID, b.EventID))
	}
	slices.SortFunc(w.Gains, compareGain)
	slices.SortFunc(w.AverageGains, compareGain)
	// Compare relative gaps so that move counts and different time scales can share a list.
	slices.SortFunc(w.NearPBs, func(a, b types.SummaryNearPB) int {
		return cmp.Or(cmp.Compare(int64(a.Gap)*int64(b.Before), int64(b.Gap)*int64(a.Before)),
			cmp.Compare(a.EventID, b.EventID), cmp.Compare(a.Kind, b.Kind))
	})
	slices.SortFunc(w.Consistency, func(a, b types.SummaryConsistency) int {
		return cmp.Or(cmp.Compare(b.NearBest*a.Rounds, a.NearBest*b.Rounds), cmp.Compare(b.Rounds, a.Rounds), cmp.Compare(a.EventID, b.EventID))
	})
	slices.SortFunc(w.Placements, func(a, b types.SummaryPlacement) int {
		return cmp.Or(cmp.Compare(a.Place, b.Place), cmp.Compare(b.Podiums, a.Podiums), cmp.Compare(b.Finals, a.Finals), cmp.Compare(a.EventID, b.EventID))
	})
}

func (w summaryWindow) addNearPB(id, kind, meet string, previous, best int) {
	if previous <= 0 || best < previous || best*100 > previous*105 {
		return
	}
	w.NearPBs = append(w.NearPBs, types.SummaryNearPB{EventID: id, Kind: kind, MeetID: meet,
		Before: previous, Best: best, Gap: best - previous})
}

func appendGain(rows []types.SummaryGain, id string, previous, first, best int) []types.SummaryGain {
	// Use the first valid round for a new event or career, even if a later
	// round at that same competition is better. Flag the baseline explicitly.
	before := cmp.Or(previous, first)
	if best <= 0 || best >= before {
		return rows
	}
	percent := math.Round(1000*float64(before-best)/float64(before)) / 10
	return append(rows, types.SummaryGain{EventID: id, FromFirst: previous == 0, Before: before, Best: best, Percent: percent})
}

func averageConsistency(id string, scores []int) types.SummaryConsistency {
	slices.Sort(scores)
	n := len(scores)
	// Round half a centisecond (or half a hundredth of a move) up for display.
	median := (scores[(n-1)/2] + scores[n/2] + 1) / 2
	near := 0
	for _, v := range scores {
		if v*100 <= scores[0]*105 {
			near++
		}
	}
	return types.SummaryConsistency{EventID: id, Best: scores[0], Median: median, Rounds: n, NearBest: near,
		Percent: math.Round(1000*float64(near)/float64(n)) / 10}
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
