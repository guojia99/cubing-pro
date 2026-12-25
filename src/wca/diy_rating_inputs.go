package wca

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

// Read members, PBs and competition history from the same WCA export even if
// a sync replaces the active database while a large board is loading.
func (w *wca) GetDiyRatingRoster(ctx context.Context, ids []string) ([]types.DiyRatingMember, error) {
	snapshot, name := w.ratingDatabase()
	members, err := diyRankingMembers(ctx, snapshot, ids)
	if err != nil {
		return nil, err
	}
	rows := make([]types.DiyRatingMember, 0, len(members))
	// Bound the SQL IN lists and the temporary attempt maps, not the HTTP response.
	for batch := range slices.Chunk(members, 100) {
		valid := make([]string, 0, len(batch))
		for _, member := range batch {
			if member.SubID == 1 && len(member.WcaID) == 10 {
				valid = append(valid, member.WcaID)
			}
		}
		inputs, err := w.diyRatingInputs(ctx, snapshot, valid)
		if err != nil {
			return nil, err
		}
		for _, member := range batch {
			rows = append(rows, types.DiyRatingMember{Member: member, Input: inputs[member.WcaID]})
		}
	}
	if len(rows) > 0 && snapshot != nil {
		_, _, _, targets := w.rankCounts.forDB(snapshot)
		rows[0].RatingTargets = ratingSnapshot(name, targets)
	}
	return rows, nil
}

func (w *wca) GetDiyRatingInputs(ctx context.Context, ids []string) (map[string]*types.DiyRatingInput, error) {
	db, _ := w.ratingDatabase()
	return w.diyRatingInputs(ctx, db, ids)
}

func (w *wca) diyRatingInputs(ctx context.Context, snapshot *gorm.DB, ids []string) (map[string]*types.DiyRatingInput, error) {
	people := make(map[string]*types.DiyRatingInput, len(ids))
	if len(ids) == 0 {
		return people, nil
	}
	if snapshot == nil {
		return nil, errors.New("WCA database unavailable")
	}
	db := snapshot.WithContext(ctx)
	for _, id := range ids {
		people[id] = &types.DiyRatingInput{
			Records:      make(map[string]map[string]types.DiyRatingPB),
			Competitions: []types.DiyRatingCompetition{},
			Results:      []types.DiyRatingResult{},
		}
	}
	singles, averages, participants, _ := w.rankCounts.forDB(snapshot)
	if singles == nil || averages == nil {
		return nil, errors.New("WCA world rank statistics unavailable")
	}
	if err := loadRatingPBs(db, ids, people, singles, averages, participants); err != nil {
		return nil, err
	}

	var results []types.DiyRatingResult
	if err := db.Table("results").Select("id, person_id, competition_id, event_id, round_type_id, pos, best, average, regional_single_record, regional_average_record").
		Where("person_id IN ?", ids).Find(&results).Error; err != nil {
		return nil, err
	}
	resultIDs := make([]int64, len(results))
	for i := range results {
		resultIDs[i] = results[i].ID
	}
	attempts, err := loadAttemptValues(db, resultIDs)
	if err != nil {
		return nil, err
	}

	// Several people can attend the same competition, across many rounds.
	// Fetch each competition once and count it once per attending competitor.
	var compIDs []string
	attendees := make(map[string]map[string]bool)
	for _, row := range results {
		person := people[row.PersonID]
		row.Attempts = attempts[row.ID]
		person.Results = append(person.Results, row)
		if attendees[row.CompetitionID] == nil {
			compIDs = append(compIDs, row.CompetitionID)
			attendees[row.CompetitionID] = make(map[string]bool)
		}
		if !attendees[row.CompetitionID][row.PersonID] {
			attendees[row.CompetitionID][row.PersonID] = true
			person.CompetitionCount++
		}
	}
	for batch := range slices.Chunk(compIDs, 500) {
		var comps []types.Competition
		if err := db.Select("id, name, year, month, day").Where("id IN ?", batch).Find(&comps).Error; err != nil {
			return nil, err
		}
		// Older WCA exports without the optional championships table use the
		// same attendance-only score as the player profile. Retry actual failures.
		if err := setChampionshipTypes(db, batch, comps); err != nil && (ctx.Err() != nil || db.Migrator().HasTable(&types.Championship{})) {
			return nil, err
		}
		for _, c := range comps {
			date := time.Date(int(c.Year), time.Month(c.Month), int(c.Day), 0, 0, 0, 0, time.UTC)
			comp := types.DiyRatingCompetition{ID: c.ID, Name: c.Name, StartDate: date.Format(time.DateOnly), ChampionshipTypes: c.ChampionshipTypes}
			for id := range attendees[c.ID] {
				people[id].Competitions = append(people[id].Competitions, comp)
			}
		}
	}
	return people, nil
}

func loadRatingPBs(db *gorm.DB, ids []string, people map[string]*types.DiyRatingInput, singles, averages map[string]rankStats, participants map[string]int) error {
	for metric, stats := range map[string]map[string]rankStats{"single": singles, "average": averages} {
		var rows []types.RanksSingle
		if err := db.Table("ranks_"+metric).Select("person_id, event_id, best, world_rank, country_rank").
			Where("person_id IN ? AND best > 0", ids).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			records := people[row.PersonID].Records
			if records[row.EventID] == nil {
				records[row.EventID] = make(map[string]types.DiyRatingPB)
			}
			records[row.EventID][metric] = types.DiyRatingPB{
				Best: row.Best, WorldRank: row.WorldRank, CountryRank: row.CountryRank,
				WorldParticipants: participants[row.EventID],
				WorldTopTimes:     stats[row.EventID].TopTimes,
				WorldCount:        stats[row.EventID].Total, WorldBest: stats[row.EventID].Best,
			}
		}
	}
	return nil
}
