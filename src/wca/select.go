package wca

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/guojia99/cubing-pro/src/internel/database/model/wca/utils"
	"github.com/guojia99/cubing-pro/src/wca/types"
	utils_tool "github.com/guojia99/cubing-pro/src/wca/utils"
	"gorm.io/gorm"
)

func (w *wca) getRoundTypeMap() map[string]types.RoundType {
	var out = make(map[string]types.RoundType)

	var rounds []types.RoundType
	w.db.Find(&rounds)

	for _, round := range rounds {
		out[round.ID] = round
	}
	return out
}

func (w *wca) getCountryPersons(country string) []types.Person {
	if out, ok := w.cache.Get(country); ok {
		return out.([]types.Person)
	}

	cacheKey := country
	country = w.getCountryID(country)
	query := w.db.Model(&types.Person{}).Where("sub_id = ?", 1)
	if country != "" {
		query = query.Where("country_id = ?", country)
	}

	var out []types.Person
	query.Find(&out)
	w.cache.Set(cacheKey, out, time.Minute*5)
	return out
}

func (w *wca) CountryList() []types.Country {
	var out []types.Country
	w.db.Find(&out)
	return out
}

func (w *wca) GetAllCountry() map[string]types.Country {

	data, ok := w.cache.Get("GetAllCountry")
	if ok {
		return data.(map[string]types.Country)
	}

	var out = make(map[string]types.Country)

	var list []types.Country
	w.currentDB().Find(&list)

	for _, country := range list {
		out[country.ID] = country
	}

	w.cache.Set("GetAllCountry", out, time.Minute*120)
	return out
}

func (w *wca) GetPersonInfo(wcaId string) (types.PersonInfo, error) {
	db, name := w.ratingDatabase()
	var person types.Person
	if err := db.Where("wca_id = ?", wcaId).First(&person).Error; err != nil {
		return types.PersonInfo{}, fmt.Errorf("not found wca id %s", wcaId)
	}

	var results []types.Result
	if err := db.Where("person_id = ?", wcaId).Find(&results).Error; err != nil {
		return types.PersonInfo{}, err
	}

	var bestRanks []types.RanksSingle
	var avgRanks []types.RanksAverage

	if err := db.Where("person_id = ?", wcaId).Find(&bestRanks).Error; err != nil {
		return types.PersonInfo{}, err
	}
	if err := db.Where("person_id = ?", wcaId).Find(&avgRanks).Error; err != nil {
		return types.PersonInfo{}, err
	}

	singles, averages, participants, targets := w.rankCounts.forDB(db)
	var out = types.PersonInfo{
		RatingTargets:    ratingSnapshot(name, targets),
		PersonName:       person.Name,
		WcaID:            person.WcaID,
		CountryID:        person.CountryID,
		Gender:           person.Gender,
		CompetitionCount: 0,
		MedalCount: types.MedalCount{
			Gold:   0,
			Silver: 0,
			Bronze: 0,
			Total:  0,
		},
		RecordCount: types.RecordCount{
			National:    0,
			Continental: 0,
			World:       0,
			Total:       0,
		},
		PersonalRecords: make(map[string]types.PersonalRecord),
		Geos:            make([]types.PersonInfoGeo, 0),
	}

	var compsMap = make(map[string]string)
	var compIds []string
	for _, result := range results {
		compsMap[result.CompetitionID] = result.CompetitionID
		compIds = append(compIds, result.CompetitionID)
		// 记录
		if result.RegionalSingleRecord != "" {
			switch result.RegionalSingleRecord {
			case "WR":
				out.RecordCount.World += 1
			case "NR":
				out.RecordCount.National += 1
			case "AsR", "ER", "NAR", "OcR", "SAR", "AfR":
				out.RecordCount.Continental += 1
			}
			out.RecordCount.Total += 1
		}
		if result.RegionalAverageRecord != "" {
			switch result.RegionalAverageRecord {
			case "WR":
				out.RecordCount.World += 1
			case "NR":
				out.RecordCount.National += 1
			case "AsR", "ER", "NAR", "OcR", "SAR", "AfR":
				out.RecordCount.Continental += 1
			}
			out.RecordCount.Total += 1
		}

		// 排名
		switch result.FormatID {
		case "f", "c":
			if result.Pos <= 3 {
				out.MedalCount.Total += 1
			}
			if result.Pos == 1 {
				out.MedalCount.Gold += 1
			}
			if result.Pos == 2 {
				out.MedalCount.Silver += 1
			}
			if result.Pos == 3 {
				out.MedalCount.Bronze += 1
			}
		}
	}
	out.CompetitionCount = len(compsMap)

	for _, r := range bestRanks {
		if _, ok := out.PersonalRecords[r.EventID]; !ok {
			out.PersonalRecords[r.EventID] = types.PersonalRecord{
				Best: nil,
				Avg:  nil,
			}
		}

		b := &types.PersonResult{
			EventId:           r.EventID,
			Best:              r.Best,
			BestStr:           utils.ResultsTimeFormat(r.Best, r.EventID),
			PersonName:        person.Name,
			PersonId:          r.PersonID,
			WorldRank:         r.WorldRank,
			WorldParticipants: participants[r.EventID],
			WorldCount:        singles[r.EventID].Total,
			WorldBest:         singles[r.EventID].Best,
			WorldTopTimes:     singles[r.EventID].TopTimes,
			ContinentRank:     r.ContinentRank,
			CountryRank:       r.CountryRank,
		}

		cc := out.PersonalRecords[r.EventID]
		cc.Best = b
		out.PersonalRecords[r.EventID] = cc
	}
	for _, r := range avgRanks {
		if _, ok := out.PersonalRecords[r.EventID]; !ok {
			out.PersonalRecords[r.EventID] = types.PersonalRecord{
				Best: nil,
				Avg:  nil,
			}
		}

		a := &types.PersonResult{
			EventId:           r.EventID,
			Best:              r.Best,
			BestStr:           utils.ResultsTimeFormat(r.Best, r.EventID),
			PersonName:        person.Name,
			PersonId:          r.PersonID,
			WorldRank:         r.WorldRank,
			WorldParticipants: participants[r.EventID],
			WorldCount:        averages[r.EventID].Total,
			WorldBest:         averages[r.EventID].Best,
			WorldTopTimes:     averages[r.EventID].TopTimes,
			ContinentRank:     r.ContinentRank,
			CountryRank:       r.CountryRank,
		}

		cc := out.PersonalRecords[r.EventID]
		cc.Avg = a
		out.PersonalRecords[r.EventID] = cc
	}

	cts := w.GetAllCountry()
	out.CountryIso2 = cts[person.CountryID].ISO2

	// 比赛地址
	var comps []types.Competition
	db.Where("id in ?", compIds).Find(&comps)

	var geoMap = make(map[string]*types.PersonInfoGeo)
	for _, comp := range comps {
		geo := &types.PersonInfoGeo{
			CountryIso2: cts[comp.CountryID].ISO2,
			CountryID:   comp.CountryID,
			City:        comp.CityName,
			Count:       1,
		}
		if strings.Contains(comp.CityName, "Multiple") {
			continue
		}

		if slices.Contains([]string{"China"}, comp.CountryID) {
			geo.Province = comp.CityName
			if strings.Contains(comp.CityName, ",") {
				cty := strings.ReplaceAll(comp.CityName, "Province", "")
				cty = strings.ReplaceAll(cty, " ", "")
				sl := strings.Split(cty, ",")
				if len(sl) == 2 {
					geo.City = sl[0]
					geo.Province = sl[1]
				}
			}
		}

		if slices.Contains([]string{"Taiwan", "Hong Kong", "Macau"}, comp.CountryID) {
			geo.CountryID = "China"
			geo.CountryIso2 = "CN"
			if comp.CountryID == "Taiwan" {
				geo.Province = "Taiwan"
			}
		}

		key := fmt.Sprintf("%s_%s_%s", geo.CountryID, geo.Province, geo.City)
		if _, ok := geoMap[key]; ok {
			geoMap[key].Count += 1
			continue
		}
		geoMap[key] = geo
	}

	for _, geo := range geoMap {
		out.Geos = append(out.Geos, *geo)
	}

	return out, nil
}

func (w *wca) ExportToTable(filePath string) error {
	//TODO implement me
	panic("implement me")
}

func (w *wca) GetCompetition(compId string) (types.Competition, error) {
	//TODO implement me
	panic("implement me")
}

func (w *wca) GetPersonCompetition(wcaId string) ([]types.Competition, error) {
	var compIds []string
	if err := w.db.Model(&types.Result{}).Where("person_id = ? AND competition_id <> ''", wcaId).
		Distinct().Pluck("competition_id", &compIds).Error; err != nil {
		return nil, err
	}
	if len(compIds) == 0 {
		return []types.Competition{}, nil
	}

	var comps []types.Competition
	if err := w.db.Where("id IN (?)", compIds).Find(&comps).Error; err != nil {
		return nil, err
	}
	setChampionshipTypes(w.db, compIds, comps)

	var country []types.Country
	w.db.Find(&country)
	var countryMap = make(map[string]types.Country)
	for _, r := range country {
		countryMap[r.Name] = r
	}

	for idx := 0; idx < len(comps); idx++ {
		cp := comps[idx]
		comps[idx].CountryIso2 = countryMap[comps[idx].CountryID].ISO2
		comps[idx].EventIds = strings.Split(comps[idx].EventSpecs, " ")
		comps[idx].StartDate = time.Date(int(cp.Year), time.Month(cp.Month), int(cp.Day), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		comps[idx].EndDate = time.Date(int(cp.EndYear), time.Month(cp.EndMonth), int(cp.EndDay), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}

	sort.Slice(comps, func(i, j int) bool {
		if comps[i].EndYear != comps[j].EndYear {
			return comps[i].EndYear < comps[j].EndYear
		}
		if comps[i].EndMonth != comps[j].EndMonth {
			return comps[i].EndMonth < comps[j].EndMonth
		}
		return comps[i].EndDay < comps[j].EndDay
	})

	return comps, nil
}

// A nil list means the snapshot has no championship data. A known ordinary
// competition has an empty list. The rating formula distinguishes the two.
func setChampionshipTypes(db *gorm.DB, ids []string, comps []types.Competition) error {
	var rows []types.Championship
	if err := db.Select("competition_id, championship_type").Where("competition_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
		return err
	}
	byCompetition := make(map[string][]string)
	for _, row := range rows {
		byCompetition[row.CompetitionID] = append(byCompetition[row.CompetitionID], row.ChampionshipType)
	}
	for i := range comps {
		comps[i].ChampionshipTypes = append([]string{}, byCompetition[comps[i].ID]...)
	}
	return nil
}

func (w *wca) getResultAttemptMap(results []types.Result) map[int64][]int64 {
	ids := make([]int64, len(results))
	for i, result := range results {
		ids[i] = result.ID
	}
	// Profiles keep any available attempts when a batch is unavailable.
	attempts, _ := loadAttemptValues(w.db, ids)
	return attempts
}

func loadAttemptValues(db *gorm.DB, ids []int64) (map[int64][]int64, error) {
	values := make(map[int64][]int64, len(ids))
	err := forEachAttempt(db, ids, func(row types.ResultAttempt) {
		values[row.ResultID] = append(values[row.ResultID], row.Value)
	})
	return values, err
}

// Keep the published number even when an export skips an attempt.
func forEachAttempt(db *gorm.DB, ids []int64, visit func(types.ResultAttempt)) error {
	var loadErr error
	for batch := range slices.Chunk(ids, 5000) {
		var rows []types.ResultAttempt
		if err := db.Select("result_id, attempt_number, value").Where("result_id IN ?", batch).
			Order("result_id, attempt_number").Find(&rows).Error; err != nil {
			loadErr = err
			continue
		}
		for _, row := range rows {
			visit(row)
		}
	}
	return loadErr
}

func (w *wca) setResultAttempts(results []types.Result) []types.Result {
	resultAttemptMap := w.getResultAttemptMap(results)

	for idx := 0; idx < len(results); idx++ {
		r := results[idx]
		attempts := resultAttemptMap[r.ID]

		results[idx].BestIndex = -1
		results[idx].WorstIndex = -1
		results[idx].Attempts = attempts

		if len(results[idx].Attempts) != 5 {
			continue
		}

		// 1. 找 BestIndex：最小的正数
		bestIndex := -1
		for i, v := range attempts {
			if v > 0 {
				if bestIndex == -1 || v < attempts[bestIndex] {
					bestIndex = i
				}
			}
		}

		// 2. 找 WorstIndex：优先负数，否则最大正数
		worstIndex := -1
		for i, v := range attempts {
			if worstIndex == -1 {
				worstIndex = i
				continue
			}

			curr := attempts[worstIndex]
			// 如果当前 v 是无效（<0），而 curr 是有效（>=0），v 更差
			if v < 0 && curr >= 0 {
				worstIndex = i
			} else if v >= 0 && curr < 0 {
				// curr 已经是无效，v 是有效，不换
				continue
			} else if v < 0 {

			} else {
				// 都是有效，选更大的（更慢）
				if v > curr {
					worstIndex = i
				}
			}
		}
		results[idx].BestIndex = bestIndex   // 可能为 -1（全无效）
		results[idx].WorstIndex = worstIndex // 至少有一个元素，不会为 -1
	}
	return results
}

func (w *wca) setCompetitionNameAndSort(results []types.Result) []types.Result {
	var compID []string
	var compMap = make(map[string]types.Competition)

	for _, result := range results {
		compID = append(compID, result.CompetitionID)
	}

	var comps []types.Competition
	w.db.Where("id in ?", compID).Find(&comps)
	for _, comp := range comps {
		compMap[comp.ID] = comp
	}

	// 填充名字
	var mp = make(map[string]string)
	var tmp = make(map[string]string)
	for _, comp := range comps {
		mp[comp.ID] = comp.Name
		tmp[comp.ID] = fmt.Sprintf("%d-%d-%d", comp.Year, int(comp.Month), int(comp.Day))
	}

	for idx := range results {
		results[idx].CompetitionName = mp[results[idx].CompetitionID]
		results[idx].CompetitionTime = tmp[results[idx].CompetitionID]
	}

	eventOrder := buildEventOrderMap()
	roundOrder := w.getRoundTypeMap()
	// 基于比赛时间排序和项目进行排序
	sort.Slice(results, func(i, j int) bool {
		a, b := results[i], results[j]

		// 比赛时间排序
		compA := compMap[a.CompetitionID]
		compB := compMap[b.CompetitionID]

		// 比较年
		if compA.EndYear != compB.EndYear {
			return compA.EndYear < compB.EndYear
		}
		// 比较月
		if compA.EndMonth != compB.EndMonth {
			return compA.EndMonth < compB.EndMonth
		}
		// 比较日
		if compA.EndDay != compB.EndDay {
			return compA.EndDay < compB.EndDay
		}

		//项目排序
		orderA := eventOrder[a.EventID]
		orderB := eventOrder[b.EventID]
		if _, exists := eventOrder[a.EventID]; !exists {
			orderA = len(wcaEventsList)
		}
		if _, exists := eventOrder[b.EventID]; !exists {
			orderB = len(wcaEventsList)
		}
		if orderA != orderB {
			return orderA < orderB
		}

		// 项目轮次排序
		roundA := roundOrder[a.RoundTypeID]
		roundB := roundOrder[b.RoundTypeID]
		if roundA != roundB {
			return roundA.Rank < roundB.Rank
		}

		// 最后ID排序
		return a.ID < b.ID
	})
	return results
}

func (w *wca) GetPersonResult(wcaId string) ([]types.Result, error) {
	var out []types.Result

	if err := w.db.Where("person_id = ?", wcaId).Find(&out).Error; err != nil {
		return nil, err
	}

	if len(out) == 0 {
		return nil, nil
	}
	out = w.setResultAttempts(out)
	out = w.setCompetitionNameAndSort(out)

	return out, nil
}

func (w *wca) GetAllPersons() []types.Person {
	if data, ok := w.cache.Get("GetAllPersons"); ok {
		return data.([]types.Person)
	}

	var out []types.Person
	if err := w.db.Where("sub_id = 1").Find(&out).Error; err != nil {
		return nil
	}

	country := w.GetAllCountry()
	for idx := 0; idx < len(out); idx++ {
		out[idx].Iso2 = country[out[idx].CountryID].ISO2
	}
	w.cache.Set("GetAllPersons", out, time.Hour)
	return out
}

func (w *wca) SearchPlayers(query string) []types.Person {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}

	allPersons := w.GetAllPersons()
	if allPersons == nil {
		return nil
	}

	wcaQuery := strings.ToUpper(query)
	nameQuery := strings.ToLower(query)
	var out []types.Person
	for _, p := range allPersons {
		if strings.Contains(p.WcaID, wcaQuery) || strings.Contains(strings.ToLower(p.Name), nameQuery) {
			out = append(out, p)
		}
	}
	return out
}

func (w *wca) GetGrandSlam() []types.AllEventChampionshipsPodium {
	var out []types.AllEventChampionshipsPodium
	w.db.Find(&out)
	return out
}

func rankWithPaginate[T any](fullList []T, page, size int) ([]T, int64) {
	count := int64(len(fullList))
	start := (page - 1) * size
	if start < 0 {
		start = 0
	}
	if start >= len(fullList) {
		return nil, count
	}
	end := start + size
	if end > len(fullList) {
		end = len(fullList)
	}
	return fullList[start:end], count
}

func (w *wca) getAllAvgRankWithCache(event string) []types.RanksAverage {
	key := fmt.Sprintf("getAllAvgRankWithCache_%s", event)

	if out, ok := w.cache.Get(key); ok {
		return out.([]types.RanksAverage)
	}

	var out []types.RanksAverage
	w.db.Where("event_id = ?", event).Find(&out)
	w.cache.Set(key, out, time.Hour)
	return out
}

func (w *wca) getAllSingleRankWithCache(event string) []types.RanksSingle {
	key := fmt.Sprintf("getAllSingleRankWithCache_%s", event)

	if out, ok := w.cache.Get(key); ok {
		return out.([]types.RanksSingle)
	}

	var out []types.RanksSingle
	w.db.Where("event_id = ?", event).Find(&out)
	w.cache.Set(key, out, time.Hour)
	return out
}

func (w *wca) rankWithEventsLoadRanks(wcaIDs, events []string, avg bool, useWorldRank bool) ([]types.RankEntry, error) {
	eventSet := make(map[string]bool)
	for _, e := range events {
		eventSet[e] = true
	}
	getRank := func(world, country int) int {
		if useWorldRank {
			return world
		}
		return country
	}

	var entries []types.RankEntry
	addFromRows := func(rows interface{}) {
		switch r := rows.(type) {
		case []types.RanksAverage:
			for _, x := range r {
				if rank := getRank(x.WorldRank, x.CountryRank); rank > 0 && eventSet[x.EventID] {
					entries = append(entries, types.RankEntry{PersonID: x.PersonID, EventID: x.EventID, Rank: rank})
				}
			}
		case []types.RanksSingle:
			for _, x := range r {
				if rank := getRank(x.WorldRank, x.CountryRank); rank > 0 && eventSet[x.EventID] {
					entries = append(entries, types.RankEntry{PersonID: x.PersonID, EventID: x.EventID, Rank: rank})
				}
			}
		}
	}

	var personCache = make(map[string]struct{})
	for _, p := range wcaIDs {
		personCache[p] = struct{}{}
	}

	for _, e := range events {
		if avg {
			var avgRow []types.RanksAverage
			for _, x := range w.getAllAvgRankWithCache(e) {
				if _, ok := personCache[x.PersonID]; ok {
					avgRow = append(avgRow, x)
				}
			}
			addFromRows(avgRow)
		} else {
			var singleRow []types.RanksSingle
			for _, x := range w.getAllSingleRankWithCache(e) {
				if _, ok := personCache[x.PersonID]; ok {
					singleRow = append(singleRow, x)
				}
			}
			addFromRows(singleRow)
		}
	}
	return entries, nil
}

func (w *wca) getRankWithEventsFullList(events []string, country string, persons []types.Person, avg bool) (out []types.RankWithEventsStatic, err error) {
	useWorldRank := country == ""
	if len(persons) == 0 {
		return nil, nil
	}

	wcaIDSet := make(map[string]types.Person)
	for _, p := range persons {
		wcaIDSet[p.WcaID] = p
	}
	wcaIDs := make([]string, 0, len(wcaIDSet))
	for id := range wcaIDSet {
		wcaIDs = append(wcaIDs, id)
	}

	entries, err := w.rankWithEventsLoadRanks(wcaIDs, events, avg, useWorldRank)
	if err != nil {
		return nil, err
	}

	personEventRank := make(map[string]map[string]int)
	for _, e := range entries {
		if personEventRank[e.PersonID] == nil {
			personEventRank[e.PersonID] = make(map[string]int)
		}
		personEventRank[e.PersonID][e.EventID] = e.Rank
	}

	defaultRank := make(map[string]int)
	for _, evt := range events {
		cnt := 0
		for _, m := range personEventRank {
			if _, ok := m[evt]; ok {
				cnt++
			}
		}
		defaultRank[evt] = cnt + 1
	}

	participantSums := make(map[string]int)
	for personID, eventRanks := range personEventRank {
		hasAtLeastOne := false
		sum := 0
		for _, evt := range events {
			if r, ok := eventRanks[evt]; ok {
				hasAtLeastOne = true
				sum += r
			} else {
				sum += defaultRank[evt]
			}
		}
		if hasAtLeastOne {
			participantSums[personID] = sum
		}
	}

	var items []types.RankWithEventsStatic
	for personID, sum := range participantSums {
		if p, ok := wcaIDSet[personID]; ok {
			perEvent := personEventRank[personID]
			rankEntries := make([]types.RankEntry, 0, len(events))
			for _, evt := range events {
				if r, ok := perEvent[evt]; ok {
					rankEntries = append(rankEntries, types.RankEntry{
						PersonID: personID,
						EventID:  evt,
						Rank:     r,
					})
				} else {
					rankEntries = append(rankEntries, types.RankEntry{
						PersonID: personID,
						EventID:  evt,
						Rank:     defaultRank[evt],
						Missing:  true,
					})
				}
			}
			items = append(items, types.RankWithEventsStatic{
				WcaID:      p.WcaID,
				Name:       p.Name,
				Rank:       0,
				Count:      sum,
				Country:    p.CountryID,
				RankEntrys: rankEntries,
			})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Count < items[j].Count })

	fullList := make([]types.RankWithEventsStatic, 0, len(items))
	rank := 1
	for i := 0; i < len(items); i++ {
		if i > 0 && items[i].Count != items[i-1].Count {
			rank = i + 1
		}
		items[i].Rank = rank
		fullList = append(fullList, items[i])
	}

	return fullList, nil
}
func (w *wca) updateEvents(events []string, avg bool) []string {

	// 使用平均时过滤掉 333mbf（无平均）
	if avg {
		filtered := make([]string, 0, len(events))
		for _, e := range events {
			if e != "333mbf" {
				filtered = append(filtered, e)
			}
		}
		events = filtered
	}

	// events 为空则使用全项目
	if len(events) == 0 {
		events = make([]string, len(wcaEventsList))
		copy(events, wcaEventsList)
	}

	return events
}

func (w *wca) GetRankWithEvents(events []string, country string, avg bool, page int, size int) (out []types.RankWithEventsStatic, count int64, err error) {
	events = w.updateEvents(events, avg)
	persons := w.getCountryPersons(country)

	fullList, err := w.getRankWithEventsFullList(events, country, persons, avg)
	if err != nil {
		return nil, 0, err
	}
	if len(fullList) == 0 {
		return nil, 0, nil
	}
	out, count = rankWithPaginate(fullList, page, size)
	return out, count, nil
}

type personRank struct {
	singles []types.RanksSingle
	avgs    []types.RanksAverage
}

func (w *wca) cacheSingleAndAverageRank() map[string]*personRank {
	key := "_cacheSingleAndAverageRank_cache"
	if out, ok := w.cache.Get(key); ok {
		return out.(map[string]*personRank)
	}

	var singles []types.RanksSingle
	var avgs []types.RanksAverage
	w.db.Find(&singles)
	w.db.Find(&avgs)

	var out = make(map[string]*personRank)

	for _, single := range singles {
		if _, ok := out[single.PersonID]; !ok {
			out[single.PersonID] = &personRank{
				singles: make([]types.RanksSingle, 0),
				avgs:    make([]types.RanksAverage, 0),
			}
		}

		out[single.PersonID].singles = append(out[single.PersonID].singles, single)
	}

	for _, avg := range avgs {
		if _, ok := out[avg.PersonID]; !ok {
			out[avg.PersonID] = &personRank{
				avgs:    make([]types.RanksAverage, 0),
				singles: make([]types.RanksSingle, 0),
			}
		}
		out[avg.PersonID].avgs = append(out[avg.PersonID].avgs, avg)
	}
	w.cache.Set(key, out, time.Minute*30)
	return out
}

func (w *wca) getSingleAndAverageRanks(country string) ([]types.RanksSingle, []types.RanksAverage) {
	// 只查询一次：person 列表、singles、avgs
	persons := w.getCountryPersons(country)

	if len(persons) == 0 {
		return nil, nil
	}

	var singles []types.RanksSingle
	var avgs []types.RanksAverage

	cache := w.cacheSingleAndAverageRank()
	for _, person := range persons {
		pp, ok := cache[person.WcaID]
		if !ok {
			continue
		}

		singles = append(singles, pp.singles...)
		avgs = append(avgs, pp.avgs...)
	}
	return singles, avgs
}

// // getCountryBestWithEventGroupRankOnlyCountry 国家现场算
func (w *wca) getCountryBestWithEventGroupRankOnlyCountry(wcaId string, avg bool) (out []types.RankWithEventsGrouptatic, err error) {

	var person types.Person
	if err = w.db.Where("wca_id = ?", wcaId).Where("sub_id = 1").First(&person).Error; err != nil {
		return nil, err
	}

	singles, avgs := w.getSingleAndAverageRanks(person.CountryID)

	globalData := make(map[string]map[string]int)
	if avg {
		for _, r := range avgs {
			if r.EventID == "333mbf" {
				continue
			}
			rankVal := r.CountryRank
			if rankVal <= 0 {
				continue
			}
			if globalData[r.PersonID] == nil {
				globalData[r.PersonID] = make(map[string]int)
			}
			globalData[r.PersonID][r.EventID] = rankVal
		}
	} else {
		for _, r := range singles {
			rankVal := r.CountryRank
			if rankVal <= 0 {
				continue
			}
			if globalData[r.PersonID] == nil {
				globalData[r.PersonID] = make(map[string]int)
			}
			globalData[r.PersonID][r.EventID] = rankVal
		}
	}

	targetEventsMap, ok := globalData[wcaId]
	if !ok || len(targetEventsMap) == 0 {
		return nil, nil
	}

	// 按 wcaEventsList 顺序得到 validEvents
	validEvents := make([]string, 0, len(targetEventsMap))
	for _, evt := range wcaEventsList {
		if _, exists := targetEventsMap[evt]; exists {
			validEvents = append(validEvents, evt)
		}
	}
	n := len(validEvents)
	if n == 0 {
		return nil, nil
	}

	// 每个项目的默认排名：该项目有成绩人数 + 1
	defaultRank := make(map[string]int)
	for _, evt := range validEvents {
		cnt := 0
		for _, m := range globalData {
			if _, exists := m[evt]; exists {
				cnt++
			}
		}
		defaultRank[evt] = cnt + 1
	}

	// 按 排名/总人数 升序排序，比值最小的项目优先计算
	sort.Slice(validEvents, func(i, j int) bool {
		r1, r2 := targetEventsMap[validEvents[i]], targetEventsMap[validEvents[j]]
		t1 := defaultRank[validEvents[i]] - 1
		t2 := defaultRank[validEvents[j]] - 1
		if t1 < 1 {
			t1 = 1
		}
		if t2 < 1 {
			t2 = 1
		}
		return float64(r1)/float64(t1) < float64(r2)/float64(t2)
	})

	// 预计算：personIdx -> eventIdx -> rank，避免内层循环 map 查找
	personIndices := make([]string, 0, len(globalData)-1)
	for pid := range globalData {
		if pid != wcaId {
			personIndices = append(personIndices, pid)
		}
	}
	m := len(personIndices)
	defaultRanks := make([]int, n)
	for i, evt := range validEvents {
		defaultRanks[i] = defaultRank[evt]
	}
	rankMatrix := make([][]int, m)
	hasRank := make([][]bool, m) // 该人在该项目是否有成绩
	for i, pid := range personIndices {
		rankMatrix[i] = make([]int, n)
		hasRank[i] = make([]bool, n)
		for j, evt := range validEvents {
			if r, ok := globalData[pid][evt]; ok {
				rankMatrix[i][j] = r
				hasRank[i][j] = true
			} else {
				rankMatrix[i][j] = defaultRanks[j]
			}
		}
	}
	targetRanks := make([]int, n)
	for j, evt := range validEvents {
		targetRanks[j] = targetEventsMap[evt]
	}

	// 组合迭代器：只枚举 2~8 个项目的组合，剪枝掉 2^n 中大部分无效 mask（约 6 倍减少）
	results := make([]struct {
		events       []string
		sumRank      int
		globalRank   int
		totalPlayers int
	}, 0, 20000)

	var maxEvents = 8
	indices := make([]int, maxEvents)

	// 核心计算
	for k := 2; k <= maxEvents && k <= n; k++ {
		for i := 0; i < k; i++ {
			indices[i] = i
		}
		for {
			targetSum := 0
			currentEvents := make([]string, 0, k)
			for i := 0; i < k; i++ {
				idx := indices[i]
				targetSum += targetRanks[idx]
				currentEvents = append(currentEvents, validEvents[idx])
			}

			betterCount := 0
			totalQualified := 0
			for i := 0; i < m; i++ {
				curHasRank := false
				otherSum := 0
				for j := 0; j < k; j++ {
					evtIdx := indices[j]
					if hasRank[i][evtIdx] {
						curHasRank = true
					}
					otherSum += rankMatrix[i][evtIdx]
					if curHasRank && otherSum >= targetSum {
						break // 剪枝
					}
				}
				if !curHasRank {
					continue
				}
				totalQualified++
				if otherSum < targetSum {
					betterCount++
				}
			}

			results = append(results, struct {
				events       []string
				sumRank      int
				globalRank   int
				totalPlayers int
			}{
				events:       currentEvents,
				sumRank:      targetSum,
				globalRank:   betterCount + 1,
				totalPlayers: totalQualified + 1,
			})

			// 下一个 k 组合
			ii := k - 1
			for ii >= 0 && indices[ii] == n-k+ii {
				ii--
			}
			if ii < 0 {
				break
			}
			indices[ii]++
			for j := ii + 1; j < k; j++ {
				indices[j] = indices[j-1] + 1
			}
		}
	}

	// 排序：GlobalRank 优先，其次 SumRank，其次 event 数量
	sort.Slice(results, func(i, j int) bool {
		if results[i].globalRank != results[j].globalRank {
			return results[i].globalRank < results[j].globalRank
		}
		if results[i].sumRank != results[j].sumRank {
			return results[i].sumRank < results[j].sumRank
		}
		return len(results[i].events) < len(results[j].events)
	})

	// 前 10，不足则全部
	topN := 20
	if len(results) < topN {
		topN = len(results)
	}
	results = results[:topN]

	out = make([]types.RankWithEventsGrouptatic, 0, topN)
	for _, r := range results {
		out = append(out, types.RankWithEventsGrouptatic{
			WcaID:  person.WcaID,
			Name:   person.Name,
			Events: r.events,
			Rank:   r.globalRank,
			Count:  r.sumRank,
		})
	}
	return out, nil
}

// GetCountryBestWithEventGroupRank 获取某个选手最佳的排列组合
func (w *wca) GetCountryBestWithEventGroupRank(wcaId string, avg bool, useWorld bool) (out []types.RankWithEventsGrouptatic, err error) {
	if !useWorld {
		return w.getCountryBestWithEventGroupRankOnlyCountry(wcaId, avg)
	}
	return nil, nil
}

func (w *wca) GetWithCompYearPersonRank(year int, country string, eventID string, avg bool, page int, size int) (out []types.RankWithPersonCompStartYear, count int64, err error) {
	query := w.db.Where("year = ?", year).Where("is_avg = ?", avg).Where("event_id = ?", eventID)
	if country != "" {
		query = query.Where("country_id = ?", w.getCountryID(country))
	}
	query.Find(&out)
	sort.Slice(out, func(i, j int) bool {
		return out[i].WorldRank < out[j].WorldRank
	})
	if len(out) <= 1 {
		return
	}

	// 排名，非多盲
	out[0].Rank = 1
	last := out[0]
	for idx := 1; idx < len(out); idx++ {
		if out[idx].Best == last.Best {
			out[idx].Rank = last.Rank
		} else {
			out[idx].Rank = idx + 1
		}
		last = out[idx]
	}

	out, count = rankWithPaginate(out, page, size)
	return
}

func (w *wca) getNotPodiumPersons(country string, bestMisser int, events []string) []types.Person {
	var out []types.Person
	persons := w.getCountryPersons(country)

	var notPodiumPerson []types.PersonPodiums
	query := w.db.Model(&types.PersonPodiums{})
	if country != "" {
		query = query.Where("country_id = ?", w.getCountryID(country))
	}
	if bestMisser != 0 {
		query = query.Where("best_podium = ?", bestMisser)
	}
	query.Find(&notPodiumPerson)

	var notPodiumMap = make(map[string]struct{})
	for _, p := range notPodiumPerson {
		if utils_tool.HasIntersection(events, p.HasPodiumEvents) {
			continue
		}
		notPodiumMap[p.PersonID] = struct{}{}
	}

	for _, person := range persons {
		if _, ok := notPodiumMap[person.WcaID]; ok {
			out = append(out, person)
		}
	}
	return out
}

func (w *wca) GetNotPodiumSor(events []string, country string, bestMisser int, avg bool, page int, size int) (out []types.RankWithEventsStatic, count int64, err error) {
	events = w.updateEvents(events, avg)
	persons := w.getNotPodiumPersons(country, bestMisser, events)

	fullList, err := w.getRankWithEventsFullList(events, country, persons, avg)
	if err != nil {
		return nil, 0, err
	}
	if len(fullList) == 0 {
		return nil, 0, nil
	}
	out, count = rankWithPaginate(fullList, page, size)
	return out, count, nil
}
