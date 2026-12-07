package _interface

import (
	"fmt"
	"math"
	"sort"

	basemodel "github.com/guojia99/cubing-pro/src/internel/database/model/base"
	"github.com/guojia99/cubing-pro/src/internel/database/model/event"
	"github.com/guojia99/cubing-pro/src/internel/database/model/result"
	wca_utils "github.com/guojia99/cubing-pro/src/internel/database/model/wca/utils"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

func diyRankingPlayer(person types.Person) Player {
	return Player{WcaID: person.WcaID, WcaName: person.Name, PlayerName: person.Name, CountryIso2: person.Iso2}
}

func DiyRankingKinch(people []types.DiyRankingPerson, events []string) []KinChSorResult {
	eventList := make([]event.Event, 0, len(events))
	for _, id := range events {
		route := event.RouteType5RoundsAvgHT
		switch id {
		case "333mbf":
			route = event.RouteTypeRepeatedly
		case "333fm", "333bf", "444bf", "555bf":
			route = event.RouteType3roundsBest
		}
		eventList = append(eventList, event.Event{StringIDModel: basemodel.StringIDModel{ID: id}, BaseRouteType: route})
	}
	return diyRankingKinch(people, eventList)
}

func diyRankingKinch(people []types.DiyRankingPerson, events []event.Event) []KinChSorResult {
	players := make([]PlayerBestResult, 0, len(people))
	for _, person := range people {
		player := PlayerBestResult{
			Player: diyRankingPlayer(person.Person),
			Single: make(map[EventID]result.Results),
			Avgs:   make(map[EventID]result.Results),
		}
		for _, ev := range events {
			record := person.Records[ev.ID]
			if record.Single <= 0 {
				continue
			}
			best := result.Results{
				EventID: ev.ID, EventRoute: ev.BaseRouteType,
				Best: float64(record.Single) / 100, Average: result.DNF,
			}
			switch ev.ID {
			case "333fm":
				best.Best = float64(record.Single)
			case "333mbf":
				solved, attempted, seconds, _ := wca_utils.Get333MBFResult(record.Single)
				best.Best = float64(2*solved - attempted)
				if best.Best <= 0 {
					continue
				}
				best.BestRepeatedlyReduction = float64(solved)
				best.BestRepeatedlyTry = float64(attempted)
				best.BestRepeatedlyTime = float64(min(seconds, 3600))
			}
			if record.Average > 0 {
				best.Average = float64(record.Average) / 100
				player.Avgs[ev.ID] = best
			}
			player.Single[ev.ID] = best
		}
		players = append(players, player)
	}

	var iter ResultIter
	rows := iter.KinChSor(nil, events, players)
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Result == rows[j].Result {
			return rows[i].WcaID < rows[j].WcaID
		}
		return rows[i].Result > rows[j].Result
	})
	for i := range rows {
		rows[i].Rank = i + 1
		if i > 0 && math.Abs(rows[i].Result-rows[i-1].Result) < 1e-9 {
			rows[i].Rank = rows[i-1].Rank
		}
	}
	return rows
}

func FormatDiyRankingScore(score int, event string, average bool) string {
	if event == "333fm" && average {
		return fmt.Sprintf("%.2f", float64(score)/100)
	}
	return wca_utils.ResultsTimeFormat(score, event)
}

func DiyRankingEventScores(people []types.DiyRankingPerson, event string, average bool) []types.DiyRankingResult {
	if average && event == "333mbf" {
		return nil
	}
	var out []types.DiyRankingResult
	for _, person := range people {
		record := person.Records[event]
		score := record.Single
		if average {
			score = record.Average
		}
		if score > 0 {
			out = append(out, types.DiyRankingResult{WcaID: person.WcaID, Name: person.Name, Score: score})
		}
	}
	RankByValue(out, func(row types.DiyRankingResult) int { return row.Score }, func(row *types.DiyRankingResult, rank int) { row.Rank = rank }, false)
	return out
}

func DiyRankingSor(people []types.DiyRankingPerson, opt SelectSorWithWcaIDsOption) []SorResult {
	rows := make([]SorResult, 0, len(people))
	for _, person := range people {
		rows = append(rows, SorResult{Player: diyRankingPlayer(person.Person), Results: []SorResultWithEvent{}})
	}

	for _, event := range opt.Events {
		for _, average := range []bool{false, true} {
			if (average && !opt.WithAvg) || (!average && !opt.WithSingle) {
				continue
			}
			scores := DiyRankingEventScores(people, event, average)
			if len(scores) == 0 {
				continue
			}
			byID := make(map[string]types.DiyRankingResult, len(scores))
			for _, item := range scores {
				byID[item.WcaID] = item
			}
			for i := range rows {
				entry := SorResultWithEvent{Event: event, IsBest: !average, Rank: len(scores) + 1}
				if score, ok := byID[rows[i].WcaID]; ok {
					entry.Rank = score.Rank
					entry.ResultString = FormatDiyRankingScore(score.Score, event, average)
				}
				rows[i].Sor += entry.Rank
				rows[i].Results = append(rows[i].Results, entry)
			}
		}
	}
	if len(rows) > 0 && len(rows[0].Results) == 0 {
		return nil
	}
	RankByValue(rows, func(row SorResult) int { return row.Sor }, func(row *SorResult, rank int) { row.Rank = rank }, false)
	return rows
}
