package rating

import (
	"slices"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

// Points are continuous (0..27). Score is the grade index, including Ex (28).
// Preserve both: top speed grades and some one-event groups differ from floor(points).
type Axis struct {
	Key    string  `json:"key"`
	Points float64 `json:"points"`
	Score  int     `json:"score"`
}

func axis(key string, points float64) Axis { return Axis{key, points, Score(points)} }

type Breakdown struct {
	Overview []Axis `json:"overview"`
	Groups   []Axis `json:"groups"`
	Events   []Axis `json:"events"`
}

type Report struct {
	Breakdown
	Overall      float64 `json:"overall"`
	GroupOverall float64 `json:"groupOverall"`
	EventOverall float64 `json:"eventOverall"`
}

var groups = []struct {
	key     string
	members []string
}{
	{"regular", []string{"222", "333", "444", "555", "666", "777", "333oh"}},
	{"other", []string{"minx", "pyram", "skewb", "clock", "sq1"}},
	{"short", []string{"222", "333", "pyram", "skewb", "clock"}},
	{"blind", []string{"333bf", "444bf", "555bf", "333mbf"}},
	{"fewest", []string{"333fm"}},
	{"cube3", []string{"333"}},
	{"cube2", []string{"222"}},
	{"big", []string{"444", "555", "666", "777"}},
	{"oneHand", []string{"333oh"}},
}

func rateGroups(events map[string]Axis, unranked map[string]bool) ([]Axis, float64) {
	out := make([]Axis, 0, len(groups))
	total := 0.
	for _, group := range groups {
		sum, best := 0., 0.
		for _, id := range group.members {
			// A valid PB with missing ranking data invalidates the group mean.
			if unranked[id] {
				sum, best = 0, 0
				break
			}
			points := events[id].Points
			sum += points
			best = max(best, points)
		}
		mean := sum / float64(len(group.members))
		if group.key == "blind" {
			mean = (60*best + 40*mean) / 100
		}
		item := axis(group.key, mean)
		if len(group.members) == 1 {
			item.Score = events[group.members[0]].Score
		}
		out = append(out, item)
		total += mean
	}
	return out, total / float64(len(groups))
}

func metric(key string, pbs []float64) Axis {
	if len(pbs) == 0 {
		return Axis{Key: key}
	}
	slices.Sort(pbs)
	slices.Reverse(pbs)
	sum, top, n := 0., 0., float64(len(pbs))
	for i, p := range pbs {
		sum += p
		if i < 3 {
			top += float64(30-10*i) * p
		}
	}
	return axis(key, (top*n+40*sum)/(100*n))
}

var weights = [...]float64{20, 25, 15, 10, 10, 5, 10, 5}

// Calculate uses global PB statistics even when a country scope is selected.
func Calculate(input *types.DiyRatingInput, calendar Calendar, today int) Report {
	var result Report
	scores := make(map[string]Axis, len(Events))
	var singles, averages []float64
	var unranked map[string]bool
	sum, covered, count := 0., 0., float64(len(Events))
	for _, event := range Events {
		records := input.Records[event]
		if event == "fto" && records == nil {
			records = input.Records["FTO"]
		}
		single, avg := ratePB(event, 0, records["single"]), performance{}
		if event != "333mbf" {
			avg = ratePB(event, 1, records["average"])
		}
		if single.points > 0 {
			singles = append(singles, single.points)
		}
		if avg.points > 0 {
			averages = append(averages, avg.points)
		}
		item := rateEvent(event, single, avg)
		if records["single"].Best > 0 || event != "333mbf" && records["average"].Best > 0 {
			covered++
			if item.Points == 0 {
				if unranked == nil {
					unranked = make(map[string]bool)
				}
				unranked[event] = true
			}
		} else if event == "fto" {
			count--
		}
		scores[event] = item
		sum += item.Points
		result.Events = append(result.Events, item)
	}
	result.EventOverall = sum / count
	result.Groups, result.GroupOverall = rateGroups(scores, unranked)
	coverage := 0.
	if sum > 0 {
		coverage = (40*27*covered + 60*sum) / (100 * count)
	}
	result.Overview = []Axis{metric("single", singles), metric("average", averages), axis("coverage", coverage)}
	result.Overview = append(result.Overview, history(input.Results, calendar, today, input.CompetitionCount)...)
	if len(singles)+len(averages) > 0 {
		var weight, total float64
		for i, item := range result.Overview {
			if item.Score > 0 {
				weight += weights[i]
				total += weights[i] * item.Points
			}
		}
		result.Overall = total / weight
	}
	return result
}
