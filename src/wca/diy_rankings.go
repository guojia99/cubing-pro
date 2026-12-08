package wca

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

func DiyRankingEvents(requested []string) []string {
	if len(requested) == 0 {
		return slices.Clone(wcaEventsList)
	}
	var events []string
	for _, event := range wcaEventsList {
		if slices.Contains(requested, event) {
			events = append(events, event)
		}
	}
	return events
}

func (w *wca) currentDB() *gorm.DB {
	w.dbMutex.RLock()
	defer w.dbMutex.RUnlock()
	return w.db
}

func (w *wca) GetDiyRankingMembers(ctx context.Context, ids []string) ([]types.Person, error) {
	return diyRankingMembers(ctx, w.currentDB(), ids)
}

func diyRankingMembers(ctx context.Context, db *gorm.DB, ids []string) ([]types.Person, error) {
	members := make([]types.Person, 0, len(ids))
	if len(ids) == 0 {
		return members, nil
	}
	if db == nil {
		return nil, errors.New("WCA database unavailable")
	}
	byID := make(map[string]types.Person, len(ids))
	for batch := range slices.Chunk(ids, 500) {
		// Iso2 is a virtual field on Person, so scan the joined column separately.
		var rows []struct {
			types.Person
			CountryIso2 string
		}
		err := db.WithContext(ctx).Table("persons AS p").
			Select("p.*, COALESCE(c.iso2, '') AS country_iso2").
			Joins("LEFT JOIN countries AS c ON c.id = p.country_id").
			Where("p.sub_id = 1 AND p.wca_id IN ?", batch).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			row.Person.Iso2 = row.CountryIso2
			byID[row.WcaID] = row.Person
		}
	}
	for _, id := range ids {
		person := byID[id]
		person.WcaID = id
		members = append(members, person)
	}
	return members, nil
}

func (w *wca) GetDiyRankingRecords(ctx context.Context, ids, events []string) ([]types.DiyRankingPerson, error) {
	db := w.currentDB()
	members, err := diyRankingMembers(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	people := make([]types.DiyRankingPerson, 0, len(members))
	byID := make(map[string]map[string]types.DiyRankingRecord, len(members))
	for _, person := range members {
		records := make(map[string]types.DiyRankingRecord)
		people = append(people, types.DiyRankingPerson{Person: person, Records: records})
		byID[person.WcaID] = records
	}
	if len(events) == 0 {
		return people, nil
	}

	for _, table := range []string{"ranks_single", "ranks_average"} {
		for batch := range slices.Chunk(ids, 500) {
			var rows []types.RanksSingle
			err := db.WithContext(ctx).Table(table).Select("person_id, event_id, best").
				Where("person_id IN ? AND event_id IN ? AND best > 0", batch, events).Find(&rows).Error
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				records := byID[row.PersonID]
				record := records[row.EventID]
				if table == "ranks_single" {
					record.Single = row.Best
				} else {
					record.Average = row.Best
				}
				records[row.EventID] = record
			}
		}
	}
	return people, nil
}

func (w *wca) GetDiyRankingResults(ctx context.Context, ids []string, query types.DiyRankingQuery) ([]types.DiyRankingResult, int64, error) {
	items := make([]types.DiyRankingResult, 0)
	if len(ids) == 0 || (query.Event == "333mbf" && query.Average) {
		return items, 0, nil
	}
	playerID := strings.ToUpper(strings.TrimSpace(query.WcaID))
	if playerID != "" && !slices.Contains(ids, playerID) {
		return items, 0, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, 0, errors.New("WCA database unavailable")
	}
	db = db.WithContext(ctx)
	page := max(1, query.Page)
	size := query.Size
	if size <= 0 {
		size = types.DefaultDiyRankingPageSize
	}
	size = min(size, 100)

	metric := "r.best"
	if query.Average {
		metric = "r.average"
	}
	columns := "r.id, r.person_id, r.person_name, r.competition_id, r.round_type_id, " + metric + " AS score"
	eligible := db.Table("results AS r").Select(columns).
		Where("r.person_id IN ? AND r.event_id = ?", ids, query.Event)
	switch query.Scope {
	case "best":
		best := eligible.Where(metric + " > 0").Select(columns + `,
			ROW_NUMBER() OVER (PARTITION BY r.person_id ORDER BY ` + metric + `, r.id) AS result_order`)
		eligible = db.Table("(?) AS best_results", best).Where("result_order = 1")
	case "first_competition":
		// Determine the event debut and its earliest recorded round before checking the score.
		first := eligible.Select(columns + `, rt.rank AS round_rank,
			ROW_NUMBER() OVER (PARTITION BY r.person_id ORDER BY
				c.year, c.month, c.day, c.end_year, c.end_month, c.end_day, c.id,
				rt.rank, r.id) AS result_order`).
			Joins("JOIN competitions AS c ON c.id = r.competition_id").
			Joins("JOIN round_types AS rt ON rt.id = r.round_type_id")
		// A competitor with no result in the opening round may still have a later result.
		earlierRound := db.Table("results AS other").Select("1").
			Joins("JOIN round_types AS rt ON rt.id = other.round_type_id").
			Where("other.competition_id = first_results.competition_id AND other.event_id = ? AND rt.rank < first_results.round_rank", query.Event)
		eligible = db.Table("(?) AS first_results", first).
			Where("result_order = 1 AND score > 0 AND NOT EXISTS (?)", earlierRound)
	default:
		eligible = eligible.Where(metric + " > 0")
	}

	// WCA stores valid results (including multi-blind tiebreaks) in ascending rank order.
	rankColumns := "eligible.*, RANK() OVER (ORDER BY score) AS place"
	if playerID == "" {
		rankColumns += ", COUNT(*) OVER () AS total"
	}
	ranked := db.Table("(?) AS eligible", eligible).Select(rankColumns)
	paged := db.Table("(?) AS ranked", ranked)
	if playerID != "" {
		// Apply the lookup after ranking, so the selected rows keep their group ranks.
		paged = paged.Select("ranked.*, COUNT(*) OVER () AS total").Where("person_id = ?", playerID)
	}
	// Clamp the offset calculation so oversized pages can't wrap around.
	offset := min(page-1, math.MaxInt/size) * size
	paged = paged.Order("place, person_id, id").Offset(offset).Limit(size)
	result := db.Table("(?) AS ranked", paged).
		Select("ranked.*, ranked.place AS `rank`, COALESCE(p.name, ranked.person_name, '') AS name, c.name AS competition_name, c.year, c.month, c.day").
		Joins("LEFT JOIN persons AS p ON p.wca_id = ranked.person_id AND p.sub_id = 1").
		Joins("LEFT JOIN competitions AS c ON c.id = ranked.competition_id").
		Order("ranked.place, ranked.person_id, ranked.id")
	var rows []struct {
		types.DiyRankingResult
		Total            int64
		Year, Month, Day int
	}
	if err := result.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		var total int64
		if page > 1 {
			count := db.Table("(?) AS eligible", eligible)
			if playerID != "" {
				count = count.Where("person_id = ?", playerID)
			}
			if err := count.Count(&total).Error; err != nil {
				return nil, 0, err
			}
		}
		return items, total, nil
	}
	for _, row := range rows {
		if row.Year > 0 {
			row.CompetitionDate = fmt.Sprintf("%04d-%02d-%02d", row.Year, row.Month, row.Day)
		}
		items = append(items, row.DiyRankingResult)
	}
	return items, rows[0].Total, nil
}
