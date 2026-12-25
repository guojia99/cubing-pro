package rating

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

// A calendar is shared by every batch. Missing championship data means that
// experience is based entirely on attendance, even for ordinary competitions.
type Competition struct {
	Day, Major int
	Known      bool
}

type Calendar map[string]Competition

func Date(t time.Time) int { return int(t.UTC().Unix() / 86400) }

func (c Calendar) Add(id string, day time.Time, championships []string) {
	entry := Competition{Day: Date(day), Known: championships != nil}
	for _, kind := range championships {
		switch {
		case kind == "world":
			entry.Major = 4
		case strings.HasPrefix(kind, "_"):
			entry.Major = max(entry.Major, 2)
		case kind != "":
			entry.Major = max(entry.Major, 1)
		}
	}
	c[id] = entry
}

var roundOrder = map[string]int{"f": 1, "c": 1, "b": 1, "3": 3, "g": 3, "2": 5, "e": 5, "1": 7, "d": 7, "h": 9, "0": 9}

func round(code string) int {
	if n := roundOrder[code]; n != 0 {
		return n
	}
	return 10
}

func honors(r types.DiyRatingResult) int {
	n := 0
	if round(r.RoundTypeID) == 1 && r.Best > 0 && r.Pos >= 1 && r.Pos <= 3 {
		n = 4 - int(r.Pos)
	}
	for _, record := range []string{r.RegionalSingleRecord, r.RegionalAverageRecord} {
		switch record {
		case "WR":
			n += 100
		case "NR":
			n += 5
		case "AsR", "ER", "NAR", "OcR", "SAR", "AfR", "CR":
			n += 20
		}
	}
	return n
}

func median(values []float64) float64 {
	slices.Sort(values)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return values[mid]
	}
	return (values[mid-1] + values[mid]) / 2
}

func consistency(values []float64) float64 {
	loss := 0.
	for i, v := range values {
		var window [8]float64
		neighbors := append(window[:0], values[max(0, i-4):i]...)
		neighbors = append(neighbors, values[i+1:min(len(values), i+5)]...)
		center := median(neighbors)
		deviation := math.Abs(v-center) / max(1, center)
		loss += clamp((deviation - .05) / (.35 - .05))
	}
	return 1 - loss/float64(len(values))
}

type period struct {
	day   int
	value float64
}

type sample struct {
	id                   string
	day, single, average int
	solves               []float64
}

type series struct {
	attempts int
	samples  []sample
}

func value(event string, v int) float64 {
	if event == "333mbf" {
		return float64(99 - v/10000000)
	}
	return float64(v)
}

func (s *series) add(row types.DiyRatingResult, day int) {
	if len(s.samples) == 0 || s.samples[len(s.samples)-1].id != row.CompetitionID {
		s.samples = append(s.samples, sample{id: row.CompetitionID, day: day})
	}
	m := &s.samples[len(s.samples)-1]
	if row.Best > 0 && (m.single == 0 || row.Best < m.single) {
		m.single = row.Best
	}
	if row.Average > 0 && (m.average == 0 || row.Average < m.average) && row.EventID != "333mbf" {
		m.average = row.Average
	}
	for i := len(row.Attempts) - 1; i >= 0; i-- {
		v := row.Attempts[i]
		if v > 0 {
			m.solves = append(m.solves, value(row.EventID, int(v)))
		}
		if v > 0 || v == -1 {
			s.attempts++
		}
	}
}

// Periods are anchored at the newest competition, not at the preceding one.
func periods(event string, samples []sample, avg bool) []period {
	var out []period
	var values []float64
	anchor := 0
	for _, m := range samples {
		v := m.single
		if avg {
			v = m.average
		}
		if v <= 0 {
			continue
		}
		if len(values) == 0 || anchor-m.day > 14 {
			if len(values) > 0 {
				out = append(out, period{anchor, median(values)})
			}
			anchor = m.day
			values = values[:0]
		}
		values = append(values, value(event, v))
	}
	if len(values) > 0 {
		out = append(out, period{anchor, median(values)})
	}
	return out
}

func change(event string, ps []period) float64 {
	// Theil–Sen slope, measured over at most one year of observed change.
	slopes := make([]float64, 0, len(ps)*(len(ps)-1)/2)
	centers := make([]float64, len(ps))
	for i, p := range ps {
		centers[i] = p.value
		for _, q := range ps[i+1:] {
			slopes = append(slopes, (q.value-p.value)/float64(p.day-q.day))
		}
	}
	delta := median(slopes) * float64(min(365, ps[0].day-ps[len(ps)-1].day)) / max(1, median(centers))
	if event == "333mbf" {
		delta = -delta
	}
	return clamp(.5 + delta/.4)
}

func trend(event string, samples []sample, today int) (float64, bool) {
	if len(samples) < 6 {
		return 0, false
	}
	ps := periods(event, samples, true)
	if len(ps) < 6 {
		ps = periods(event, samples, false)
	}
	if len(ps) < 6 {
		return 0, false
	}
	n := 0
	for n < len(ps) && today-ps[n].day < 365 {
		n++
	}
	rate := change(event, ps)
	if n >= 4 {
		weight := .8
		rate = rate*weight + change(event, ps[:n])*(1-weight)
	}
	return rate, true
}

func ratio(key string, rate float64, available bool) Axis {
	if !available {
		return Axis{Key: key}
	}
	return axis(key, 1+26*clamp(rate))
}

func curves(samples map[string]*series, today int) (Axis, Axis) {
	var attempts, successes, completionWeight, curveWeight, trends int
	var completion, curve, improvement float64
	for _, event := range Events {
		s := samples[event]
		if s == nil {
			continue
		}
		if v, ok := trend(event, s.samples, today); ok {
			trends++
			improvement += v
		}
		if s.attempts == 0 {
			continue
		}
		solves := make([]float64, 0, s.attempts)
		centers := make([]float64, 0, len(s.samples))
		for _, m := range s.samples {
			if len(m.solves) > 0 {
				solves = append(solves, m.solves...)
				centers = append(centers, median(m.solves))
			}
		}
		attempts += s.attempts
		successes += len(solves)
		w := min(20, s.attempts)
		completion += float64(w*len(solves)) / float64(s.attempts)
		completionWeight += w
		if len(solves) >= 5 {
			rate := consistency(solves)
			if len(centers) >= 5 {
				weight := .7
				rate = consistency(centers)*weight + rate*(1-weight)
			}
			w = min(20, len(solves))
			curve += float64(w) * rate
			curveWeight += w
		}
	}
	neutral := max(0, 3-trends)
	stability := (curve / float64(max(1, curveWeight))) * (completion / float64(max(1, completionWeight)))
	hasStability := attempts >= 20 && (curveWeight > 0 || successes == 0)
	trendMean := (improvement + float64(neutral)/2) / float64(trends+neutral)
	return ratio("stability", stability, hasStability), ratio("improvement", trendMean, trends > 0)
}

func history(rows []types.DiyRatingResult, calendar Calendar, today, career int) []Axis {
	seen := make(map[string]bool)
	active, majors, honor, valid := 0, 0, 0, 0
	known := false
	recent := make([]*types.DiyRatingResult, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		honor += honors(*r)
		id := r.CompetitionID
		c, ok := calendar[id]
		if !seen[id] {
			seen[id] = true
			if ok && c.Day <= today {
				valid++
				if today-c.Day < 365 {
					active++
				}
				majors += c.Major
				known = known || c.Known
			}
		}
		if ok && c.Day <= today {
			recent = append(recent, r)
		}
	}
	slices.SortFunc(recent, func(a, b *types.DiyRatingResult) int {
		if a.CompetitionID != b.CompetitionID {
			if d := calendar[b.CompetitionID].Day - calendar[a.CompetitionID].Day; d != 0 {
				return d
			}
			// WCA export IDs are ASCII. Compare letters case-insensitively first.
			if d := cmp.Compare(strings.ToLower(b.CompetitionID), strings.ToLower(a.CompetitionID)); d != 0 {
				return d
			}
			return cmp.Compare(a.CompetitionID, b.CompetitionID)
		}
		if d := round(a.RoundTypeID) - round(b.RoundTypeID); d != 0 {
			return d
		}
		return cmp.Compare(b.ID, a.ID)
	})
	samples := make(map[string]*series)
	for _, r := range recent {
		s := samples[r.EventID]
		if s == nil {
			s = &series{}
			samples[r.EventID] = s
		}
		s.add(*r, calendar[r.CompetitionID].Day)
	}
	stability, improvement := curves(samples, today)
	if career == 0 {
		career = len(seen)
	}
	experience := min(1, math.Sqrt(float64(career)/100))
	if known {
		weight := .8
		experience = experience*weight + min(1, math.Sqrt(float64(majors)/20))*(1-weight)
	}
	return []Axis{
		stability, improvement,
		ratio("activity", math.Sqrt(float64(active)/24), valid > 0),
		ratio("experience", experience, career > 0),
		ratio("honors", math.Sqrt(float64(honor)/100), len(rows) > 0),
	}
}
