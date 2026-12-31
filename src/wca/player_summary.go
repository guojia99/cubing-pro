package wca

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	drivermysql "github.com/go-sql-driver/mysql"
	wca_model "github.com/guojia99/cubing-pro/src/internel/database/model/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const summaryVersion = 10

func summarySpans(year, firstYear int) [5]int {
	return [5]int{1, 3, 5, 10, year - min(year, firstYear) + 1}
}

func validSummary(report *types.PlayerSummary, id string, year int) bool {
	spans := summarySpans(year, report.FirstYear)
	if report.WcaID != id || report.Year != year || report.Meets == nil || len(report.Periods) != len(spans) {
		return false
	}
	for i, p := range report.Periods {
		if p.Years != spans[i] || p.Career != (i == len(spans)-1) || p.StartYear != year-p.Years+1 ||
			p.Events == nil || p.Cities == nil || len(p.Events) != p.EventCount || len(p.Cities) != p.CityCount ||
			p.Trend == nil || p.Peaks == nil || p.Debuts == nil || p.Peers == nil || len(p.Calendar) != 12*p.Years ||
			p.Gains == nil || p.AverageGains == nil || p.NearPBs == nil || p.Consistency == nil || p.Placements == nil || p.BestRanks == nil {
			return false
		}
		for _, event := range p.Events {
			if event.History == nil || event.AverageHistory == nil || (event.Source != nil && event.Source.Scrambles == nil) {
				return false
			}
		}
	}
	return true
}

func (w *wca) GetPlayerSummary(ctx context.Context, store *gorm.DB, id string, year int) (*types.PlayerSummary, error) {
	if IsRestrictedPlayer(id) {
		return nil, gorm.ErrRecordNotFound
	}
	snapshot, source := w.rawDatabase()
	if snapshot == nil || store == nil {
		return nil, errors.New("WCA summary database unavailable")
	}
	date, err := time.Parse("wca_20060102", source)
	if err != nil {
		return nil, err
	}
	store = store.WithContext(ctx)
	var cached wca_model.PlayerSummary
	if err = store.Where("wca_id = ? AND year = ?", id, year).Limit(1).Find(&cached).Error; err != nil {
		return nil, err
	}
	var report types.PlayerSummary
	cachedDate, dateErr := time.Parse("wca_20060102", cached.Source)
	fresh := dateErr == nil && (!cachedDate.Before(date) || cachedDate.Year() > year)
	if fresh && cached.Version == summaryVersion && json.Unmarshal(cached.Payload, &report) == nil && validSummary(&report, id, year) {
		return &report, nil
	}
	db := snapshot.WithContext(ctx)
	var person types.Person
	if err = db.Select("wca_id, name").Where("wca_id = ? AND sub_id = 1", id).Take(&person).Error; err != nil {
		return nil, err
	}
	var rows []summaryRound
	err = db.Table("results r").Select(`r.id, r.competition_id, r.event_id, r.round_type_id,
		r.pos, r.best, r.average, rt.final AS is_final,
		c.name, c.city_name, c.country_id, c.latitude_microdegrees AS lat, c.longitude_microdegrees AS lng, `+diyRankingCompetitionDay+` AS competition_day`).
		Joins("JOIN competitions c ON c.id = r.competition_id").Joins("JOIN round_types rt ON rt.id = r.round_type_id").
		Where("r.person_id = ? AND c.cancelled = 0", id).Order("competition_day, r.competition_id, rt.rank, r.id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	report = types.PlayerSummary{WcaID: id, Name: person.Name, Year: year, AsOf: date.Format(time.DateOnly), FirstYear: year}
	if len(rows) > 0 {
		report.FirstYear = rows[0].CompetitionDay / 10000
	}
	var ids []int64
	report.Meets = make(map[string]types.SummaryCompetition)
	byID := make(map[int64]*summaryRound)
	for i := range rows {
		r := &rows[i]
		y := r.CompetitionDay / 10000
		if y <= year {
			ids = append(ids, r.ID)
			byID[r.ID] = r
			if _, ok := report.Meets[r.CompetitionID]; !ok {
				report.Meets[r.CompetitionID] = types.SummaryCompetition{ID: r.CompetitionID, Name: r.Name, Date: formatDiyRankingCompetitionDay(r.CompetitionDay)}
			}
		}
	}
	values := make(map[int64][]int64, len(ids))
	err = forEachAttempt(db, ids, func(a types.ResultAttempt) {
		r := byID[a.ResultID]
		if r.BestAttempt == 0 && a.Value > 0 && int(a.Value) == r.Best {
			r.BestAttempt = int(a.AttemptNumber)
		}
		values[a.ResultID] = append(values[a.ResultID], a.Value)
	})
	if err != nil {
		return nil, err
	}
	report.Periods = summaryPeriods(year, rows, values)
	if err = summaryScrambles(db, report.Periods); err != nil {
		return nil, err
	}
	if err = summaryPeers(db, id, report.Meets, report.Periods); err != nil {
		return nil, err
	}
	if err = summaryBestRanks(db, &report); err != nil {
		// Older snapshots may not have the monthly tables. Still serve the
		// recap, but don't permanently archive it without the optional ranks.
		var mysqlErr *drivermysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1146 {
			return &report, nil
		}
		return nil, err
	}
	if cached.Version > summaryVersion || cachedDate.After(date) {
		return &report, nil
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	row := wca_model.PlayerSummary{WcaID: id, Year: year, Source: source, Version: summaryVersion, Payload: payload}
	// A request still reading yesterday's database must not replace a newer edition.
	if cached.WcaID == "" {
		err = store.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
	} else {
		err = store.Model(&row).Where("source = ? AND version = ?", cached.Source, cached.Version).Updates(&row).Error
	}
	return &report, err
}

type summaryRound struct {
	ID                                                             int64
	CompetitionID, EventID, Name, CityName, CountryID, RoundTypeID string
	BestAttempt                                                    int
	CompetitionDay, Pos, Best, Average                             int
	Lat, Lng                                                       *int
	IsFinal                                                        bool
}

type summaryWindow struct {
	*types.SummaryPeriod
	cities   map[string]int
	events   map[string]int
	meet     types.SummaryMeet
	entered  map[string]bool
	averages map[string][]int
	finals   map[string]*types.SummaryPlacement
	pbRun    int
	pbStart  string
	dates    []string // First competition ID on each distinct day, in date order.
}

type summaryPB struct {
	value int
	date  string
}

func summaryPeriods(year int, rounds []summaryRound, attempts map[int64][]int64) []types.SummaryPeriod {
	// The career can have the same length as a fixed window. Keep its own
	// identity, including in the first season and before the player's debut.
	firstYear := year
	if len(rounds) > 0 {
		firstYear = rounds[0].CompetitionDay / 10000
	}
	spans := summarySpans(year, firstYear)
	periods := make([]types.SummaryPeriod, len(spans))
	windows := make([]summaryWindow, len(spans))
	for i, years := range spans {
		p := &periods[i]
		p.Career = i == len(spans)-1
		p.Years, p.StartYear = years, year-years+1
		p.Cities, p.Events, p.Peers = []types.SummaryCity{}, []types.SummaryEvent{}, []types.SummaryPeer{}
		for y := p.StartYear; y <= year; y++ {
			if years == 1 {
				for m := 1; m <= 12; m++ {
					p.Trend = append(p.Trend, types.SummaryBucket{Label: strconv.Itoa(m)})
				}
			} else {
				p.Trend = append(p.Trend, types.SummaryBucket{Label: strconv.Itoa(y)})
			}
		}
		p.Calendar = make([]int, 12*years)
		p.Debuts, p.Gains = []string{}, []types.SummaryGain{}
		p.NearPBs = []types.SummaryNearPB{}
		p.BestRanks = []types.SummaryRank{}
		p.AverageGains, p.Consistency, p.Placements = []types.SummaryGain{}, []types.SummaryConsistency{}, []types.SummaryPlacement{}
		windows[i] = summaryWindow{SummaryPeriod: p, cities: make(map[string]int), events: make(map[string]int), entered: make(map[string]bool),
			averages: make(map[string][]int), finals: make(map[string]*types.SummaryPlacement)}
	}
	// Compare each round to the entire career, including results before the
	// fixed windows. A first valid result counts, an equal result does not.
	singles, averages := make(map[string]summaryPB), make(map[string]summaryPB)
	seenCities, seenEvents := make(map[string]bool), make(map[string]bool)
	for _, r := range rounds {
		y, m := r.CompetitionDay/10000, r.CompetitionDay/100%100
		if y > year || m < 1 || m > 12 {
			continue
		}
		previous, previousAvg := singles[r.EventID], averages[r.EventID]
		date := formatDiyRankingCompetitionDay(r.CompetitionDay)
		city := summaryCityKey(r)
		single, average := improves(r.Best, previous.value), improves(r.Average, previousAvg.value)
		var singleRecord, averageRecord *types.SummaryRecord
		if single {
			singleRecord = brokenRecord(r.EventID, previous, r.Best, date)
			singles[r.EventID] = summaryPB{r.Best, date}
		}
		if average {
			averageRecord = brokenRecord(r.EventID, previousAvg, r.Average, date)
			averages[r.EventID] = summaryPB{r.Average, date}
		}
		for i := range windows {
			w := &windows[i]
			if y < w.StartYear {
				continue
			}
			index := y - w.StartYear
			if w.Years == 1 {
				index = m - 1
			}
			if w.Last.ID != r.CompetitionID {
				w.finishMeet()
				if date != w.Last.Date {
					w.dates = append(w.dates, r.CompetitionID)
				}
				w.Last = types.SummaryCompetition{ID: r.CompetitionID, Name: r.Name, Date: date}
				w.meet = types.SummaryMeet{SummaryCompetition: w.Last}
				if w.Competitions == 0 {
					w.First = w.Last
				}
				w.Competitions++
				w.Trend[index].Competitions++
				w.Calendar[(y-w.StartYear)*12+m-1]++
				w.addCity(r, city, !seenCities[city])
			}
			if !seenEvents[r.EventID] {
				w.Debuts = append(w.Debuts, r.EventID)
			}
			if _, ok := w.events[r.EventID]; !ok {
				w.events[r.EventID] = len(w.Events)
				w.Events = append(w.Events, types.SummaryEvent{EventID: r.EventID, PreviousBest: previous.value, PreviousAverage: previousAvg.value,
					History: []types.SummaryEventPoint{}, AverageHistory: []types.SummaryEventPoint{}})
			}
			if singleRecord != nil && (w.LongestSingle == nil || singleRecord.Days > w.LongestSingle.Days) {
				w.LongestSingle = singleRecord
			}
			if averageRecord != nil && (w.LongestAverage == nil || averageRecord.Days > w.LongestAverage.Days) {
				w.LongestAverage = averageRecord
			}
			w.addRound(r, attempts[r.ID], &w.Trend[index], single, average)
		}
		seenEvents[r.EventID], seenCities[city] = true, true
	}
	for _, w := range windows {
		w.finishMeet()
		w.finishInsights()
		w.EventCount, w.CityCount = len(w.Events), len(w.Cities)
		w.Attempts = w.Solved + w.DNF
		if w.Attempts > 0 {
			w.SuccessRate = math.Round(1000*float64(w.Solved)/float64(w.Attempts)) / 10
		}
		slices.SortFunc(w.Events, func(a, b types.SummaryEvent) int {
			return cmp.Or(cmp.Compare(b.Solved, a.Solved), cmp.Compare(b.Rounds, a.Rounds), cmp.Compare(a.EventID, b.EventID))
		})
		w.Peaks = []types.SummaryBucket{}
		peak := 0
		for _, bucket := range w.Trend {
			if bucket.Competitions > peak {
				w.Peaks = w.Peaks[:0]
				peak = bucket.Competitions
			}
			if peak > 0 && bucket.Competitions == peak {
				w.Peaks = append(w.Peaks, bucket)
			}
		}
		// Keep the earliest visited city and the most played event for ties.
		for i := range w.Cities {
			if w.TopCity == nil || w.Cities[i].Competitions > w.TopCity.Competitions {
				w.TopCity = &w.Cities[i]
			}
		}
		for i := range w.Events {
			if w.Events[i].PBs > 0 && (w.TopPBEvent == nil || w.Events[i].PBs > w.TopPBEvent.PBs) {
				w.TopPBEvent = &types.SummaryEventLead{EventID: w.Events[i].EventID, PBs: w.Events[i].PBs}
			}
		}
	}
	return periods
}

func improves(score, best int) bool { return score > 0 && (best == 0 || score < best) }

func addSummaryPoint(points []types.SummaryEventPoint, meet types.SummaryCompetition, value int) []types.SummaryEventPoint {
	if len(points) == 0 || points[len(points)-1].MeetID != meet.ID {
		return append(points, types.SummaryEventPoint{MeetID: meet.ID, Date: meet.Date, Best: value})
	}
	last := &points[len(points)-1]
	last.Best = min(last.Best, value)
	return points
}

func (w *summaryWindow) addRound(r summaryRound, values []int64, point *types.SummaryBucket, single, average bool) {
	if !w.entered[r.EventID] {
		w.entered[r.EventID] = true
		w.meet.Events++
	}
	e := &w.Events[w.events[r.EventID]]
	e.Rounds++
	w.Rounds++
	point.Rounds++
	if improves(r.Best, e.Best) {
		e.Best = r.Best
		e.Source = &types.SummaryBest{SummaryCompetition: w.Last, Round: r.RoundTypeID, Attempt: r.BestAttempt, Scrambles: []types.SummaryScramble{}}
	}
	if r.Best > 0 {
		if e.FirstSingle == 0 {
			e.FirstSingle = r.Best
		}
		e.History = addSummaryPoint(e.History, w.Last, r.Best)
	}
	if improves(r.Average, e.Average) {
		e.Average = r.Average
		e.AverageMeetID = w.Last.ID
	}
	if r.Average > 0 {
		if e.FirstAverage == 0 {
			e.FirstAverage = r.Average
		}
		e.AverageHistory = addSummaryPoint(e.AverageHistory, w.Last, r.Average)
		w.averages[r.EventID] = append(w.averages[r.EventID], r.Average)
	}
	if r.IsFinal {
		w.Finals++
		point.Finals++
		w.addFinal(r, point)
	}
	if single {
		w.SinglePBs++
		e.SinglePBs++
		point.SinglePBs++
	}
	if average {
		w.AveragePBs++
		e.AveragePBs++
		point.AveragePBs++
	}
	if single && average {
		w.DoublePBs++
	}
	for _, pb := range []bool{single, average} {
		if pb {
			w.PBs++
			e.PBs++
			point.PBs++
			w.meet.PBs++
		}
	}
	clean := len(values) > 0
	for _, v := range values {
		clean = clean && v > 0
		switch {
		case v > 0:
			e.Attempts++
			w.Solved++
			e.Solved++
			point.Solved++
			w.meet.Solved++
		case v == -1:
			e.Attempts++
			w.DNF++
		case v == -2:
			w.DNS++
		}
	}
	if clean {
		w.CleanRounds++
		e.CleanRounds++
	}
}

func summaryCityKey(r summaryRound) string {
	city := strings.TrimSpace(r.CityName)
	key := strings.ToLower(city)
	if city == "" || strings.HasPrefix(key, "multiple ") || strings.HasPrefix(key, "various ") {
		return ""
	}
	// The province suffix changed between editions of Chinese competitions.
	if r.CountryID == "China" {
		key = strings.TrimSuffix(key, " province")
	}
	return r.CountryID + "/" + key
}

func (w summaryWindow) addCity(r summaryRound, key string, fresh bool) {
	if key == "" {
		w.MultiCity++
		return
	}
	if _, ok := w.cities[key]; !ok {
		w.cities[key] = len(w.Cities)
		if fresh {
			w.NewCities++
		}
		w.Cities = append(w.Cities, types.SummaryCity{New: fresh, City: strings.TrimSpace(r.CityName), Country: r.CountryID, FirstDate: w.Last.Date})
	}
	c := &w.Cities[w.cities[key]]
	c.Competitions++
	if !c.Located && r.Lat != nil && r.Lng != nil && (*r.Lat != 0 || *r.Lng != 0) {
		c.Lat, c.Lng = float64(*r.Lat)/1e6, float64(*r.Lng)/1e6
		c.Located = math.Abs(c.Lat) <= 90 && math.Abs(c.Lng) <= 180
	}
}

// Count each peer once per shared competition, independent of how many events
// either person entered. Only resolve the names that will appear in the report.
func summaryPeers(db *gorm.DB, id string, competitions map[string]types.SummaryCompetition, periods []types.SummaryPeriod) error {
	if len(competitions) == 0 {
		return nil
	}
	ids := make([]string, 0, len(competitions))
	for comp := range competitions {
		ids = append(ids, comp)
	}
	rows, err := db.Table("results").Distinct("competition_id", "person_id").Where("competition_id IN ? AND person_id <> ? AND person_id <> ''", ids, id).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	shared := make(map[string][]string)
	for rows.Next() {
		var comp, person string
		if err = rows.Scan(&comp, &person); err != nil {
			return err
		}
		if IsRestrictedPlayer(person) {
			continue
		}
		shared[person] = append(shared[person], comp)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, meets := range shared {
		slices.SortFunc(meets, func(a, b string) int {
			return cmp.Or(cmp.Compare(competitions[a].Date, competitions[b].Date), cmp.Compare(a, b))
		})
	}
	const peerLimit = 12
	var top []string
	for i := range periods {
		p := &periods[i]
		start := strconv.Itoa(p.StartYear) + "-01-01"
		for person, meets := range shared {
			first, _ := slices.BinarySearchFunc(meets, start, func(id, date string) int {
				return cmp.Compare(competitions[id].Date, date)
			})
			n := len(meets) - first
			if n == 0 {
				continue
			}
			p.PeerCount++
			if first == 0 {
				p.NewPeers++
			} else {
				p.ReturningPeers++
			}
			if n > 1 {
				p.RepeatPeers++
			}
			peer := types.SummaryPeer{WcaID: person, Competitions: n, MeetIDs: meets[first:]}
			idx, _ := slices.BinarySearchFunc(p.Peers, peer, func(a, b types.SummaryPeer) int {
				return cmp.Or(cmp.Compare(b.Competitions, a.Competitions), cmp.Compare(a.WcaID, b.WcaID))
			})
			if idx < peerLimit {
				p.Peers = slices.Insert(p.Peers, idx, peer)
				p.Peers = p.Peers[:min(len(p.Peers), peerLimit)]
			}
		}
		for _, peer := range p.Peers {
			top = append(top, peer.WcaID)
		}
	}
	if len(top) == 0 {
		return nil
	}
	var people []types.Person
	if err = db.Select("wca_id, name").Where("wca_id IN ? AND sub_id = 1", top).Find(&people).Error; err != nil {
		return err
	}
	for _, p := range periods {
		for i, peer := range p.Peers {
			for _, person := range people {
				if person.WcaID == peer.WcaID {
					p.Peers[i].Name = person.Name
					break
				}
			}
		}
	}
	return nil
}
