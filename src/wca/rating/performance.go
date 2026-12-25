// Package rating computes world ratings for an immutable WCA export. Keep the
// rules and the shared test vectors in sync with ratingScores.ts and speedScores.ts.
package rating

import (
	"math"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

const Version = "rating-v1"

var Events = []string{"333", "222", "444", "555", "666", "777", "333bf", "333fm", "333oh", "clock", "minx", "pyram", "skewb", "sq1", "444bf", "555bf", "333mbf", "fto"}
var grades = [...]string{"", "F-", "F", "F+", "E-", "E", "E+", "D-", "D", "D+", "C-", "C", "C+", "B-", "B", "B+", "A-", "A", "A+", "S-", "S", "S+", "SS-", "SS", "SS+", "SSS-", "SSS", "SSS+", "Ex"}
var limits = [...]int{1, 3, 6, 12, 25, 50, 100, 200, 350, 500, 750, 1100, 1550, 2100, 2700, 3400, 4200, 5000, 5800, 6550, 7250, 7900, 8500, 9000, 9500, 9800, 10000}

func Score(points float64) int {
	if points <= 0 {
		return 0
	}
	return max(1, int(points))
}

func Grade(points float64) string { return grades[Score(points)] }

func Display(points float64) int {
	return min(int(math.Round(points*100)), (Score(points)+1)*100-1)
}

func percentile(rank, count int) int {
	if rank == 1 {
		return 27
	}
	if rank > 0 && rank <= count {
		for i, limit := range limits {
			if rank*10000 <= limit*count {
				return 27 - i
			}
		}
	}
	return 0
}

// S, A+, A and B targets in centiseconds, single then average.
var training = map[string][2][4]int{
	"333":   {{800, 1000, 1150, 1650}, {1000, 1200, 1400, 2000}},
	"222":   {{170, 250, 300, 450}, {310, 400, 500, 650}},
	"444":   {{3000, 3600, 4200, 5500}, {3300, 4000, 4600, 6000}},
	"555":   {{5500, 6500, 7500, 9500}, {6000, 7000, 8000, 10500}},
	"666":   {{10800, 11800, 14000, 17500}, {11500, 12500, 15000, 18500}},
	"777":   {{17000, 18000, 21000, 25500}, {18000, 19000, 22500, 27000}},
	"333oh": {{1200, 1500, 1800, 2500}, {1500, 1800, 2100, 3000}},
	"minx":  {{4600, 5400, 6300, 8500}, {5200, 6000, 7000, 9500}},
	"pyram": {{300, 450, 550, 750}, {500, 700, 850, 1100}},
	"skewb": {{250, 380, 480, 700}, {450, 600, 750, 1050}},
	"clock": {{480, 650, 800, 1100}, {600, 800, 950, 1300}},
	"sq1":   {{950, 1200, 1500, 2100}, {1250, 1500, 1800, 2600}},
}

var blindShares = map[string][2]float64{"333bf": {.60, .18}, "444bf": {.59, .15}, "555bf": {.52, .10}, "333mbf": {.63, 0}}

func speedGrade(rank, regular int) int {
	switch {
	case rank <= 10:
		return 27
	case rank <= 25:
		return 26
	case rank <= 50:
		return 25
	}
	return min(regular, 24)
}

func speed(pb types.DiyRatingPB, targets [4]int) (float64, bool) {
	t := pb.WorldTopTimes
	if t == nil || pb.WorldBest <= 0 || t.Top3 < pb.WorldBest || (targets[0] > 0 && t.Top3 >= targets[0]) ||
		t.Top10 <= t.Top3 || t.Top50 <= t.Top10 || t.Top200 <= t.Top50 || t.Top1000 <= t.Top200 {
		return 0, false
	}
	fast, high, best := float64(t.Top3), 27., float64(pb.Best)
	if best <= fast {
		return high, true
	}
	times := [...]int{t.Top10, t.Top50, t.Top200, t.Top1000, targets[0], (targets[0] + targets[1]) / 2, targets[1], targets[2], targets[3]}
	points := [...]float64{26, 25, 23, 22, 20, 19, 18, 17, 14}
	for i, value := range times {
		if value == 0 || (i < 4 && targets[0] != 0 && value >= targets[0]) {
			continue
		}
		slow := float64(value)
		if best <= slow {
			progress := fast * (slow - best) / (best * (slow - fast))
			return points[i] + (high-points[i])*progress, true
		}
		fast, high = slow, points[i]
	}
	return 2 + (high-2)*fast/best, true
}

func fewest(best, metric int) float64 {
	anchors := [2][7]int{{16, 17, 19, 22, 25, 30, 40}, {19, 20, 22, 25, 30, 35, 45}}[metric]
	points := [...]int{27, 26, 20, 17, 14, 12, 10}
	unit := 1
	if metric == 1 {
		unit = 3
		best = (best*3 + 50) / 100
	}
	if best <= anchors[0]*unit {
		return 27
	}
	for i := 1; i < len(anchors); i++ {
		if best <= anchors[i]*unit {
			return float64(points[i-1]) - float64((best-anchors[i-1]*unit)*(points[i-1]-points[i]))/float64((anchors[i]-anchors[i-1])*unit)
		}
	}
	return max(1, 10-float64(best-anchors[6]*unit)/float64(10*unit))
}

func multiValue(best int) float64 {
	return float64(99-best/10000000) + max(0, 1-float64(best/100%100000)/3600)
}

func clamp(v float64) float64 { return min(1, max(0, v)) }

type performance struct {
	points    float64
	speedRank int
	gate, ex  bool
}

func ratePB(event string, metric int, pb types.DiyRatingPB) performance {
	rank, count, best := pb.WorldRank, pb.WorldCount, pb.Best
	if best <= 0 || rank <= 0 {
		return performance{}
	}
	benchmark := pb.WorldBest
	if rank == 1 {
		benchmark = best
	}
	kinch := clamp(float64(benchmark) / float64(best))
	if event == "333mbf" && benchmark > 0 {
		kinch = clamp(multiValue(best) / multiValue(benchmark))
	}
	pct := percentile(rank, count)
	p := performance{ex: rank <= 3 && (metric == 1 || event == "333mbf")}
	if shares, blind := blindShares[event]; blind {
		if rank <= 3 {
			p.points = 27
			return p
		}
		share := shares[metric]
		if count >= rank && pb.WorldParticipants >= count {
			share = float64(count) / float64(pb.WorldParticipants)
		}
		floor := 2 + 16*(1-share)
		relative := 1.
		if count >= rank {
			relative = float64(count-rank) / float64(count-3)
		}
		strength := max(0, 1-math.Log10(float64(rank)/3)/5) * relative
		if benchmark > 0 {
			strength = .6*strength + .4*kinch
		}
		p.points = floor + (27-floor)*strength
	} else if event == "333fm" {
		p.points = fewest(best, metric)
		if metric == 0 && rank <= 3 {
			p.points = 27
		}
	} else {
		targets := training[event][metric]
		value, ok := speed(pb, targets)
		if ok || count >= 5000 {
			p.speedRank = rank
		}
		p.gate = ok && targets[0] > 0
		switch {
		case rank <= 3:
			p.points = 27
		case pct == 1:
			p.points = 1
		case ok:
			p.points = value
		case benchmark > 0 || pct > 0:
			weight, sum := 35., 0.
			if pct > 0 {
				weight += 5
				sum += float64(5 * pct)
			}
			if benchmark > 0 {
				weight += 60
				sum += 60 * (2 + 25*min(1, kinch/.8))
			}
			sum += 35 * max(2, 27-5*math.Log10(max(1, float64(rank)/10)))
			p.points = sum / weight
		}
	}
	return p
}

func rateEvent(event string, single, avg performance) Axis {
	points, primary := single.points, single
	if avg.points > 0 {
		primary = avg
		switch {
		case single.points == 0:
			points = avg.points
		case blindShares[event][0] > 0:
			if single.points <= avg.points {
				points = (70*single.points + 30*avg.points) / 100
			}
		default:
			value := single.points
			if avg.gate {
				for _, gate := range []float64{18, 19, 20} {
					if avg.points < gate {
						value = min(value, gate)
						break
					}
				}
			}
			points = (30*value + 70*avg.points) / 100
		}
	}
	score := Score(points)
	if primary.ex {
		score = 28
	} else if primary.speedRank > 0 {
		score = speedGrade(primary.speedRank, score)
	}
	return Axis{Key: event, Points: points, Score: score}
}
