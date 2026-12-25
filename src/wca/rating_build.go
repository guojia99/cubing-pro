package wca

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/rating"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

const ratingBatchSize = 512

var ratingViews = map[string]string{"overview": "overview", "groups": "group_total", "allEvents": "all_events"}

type ratingBuilder struct {
	db                *gorm.DB
	singles, averages map[string]rankStats
	participants      map[string]int
	calendar          rating.Calendar
	today             int
	buffer            bytes.Buffer
	compressor        *zlib.Writer
}

type ratingPerson struct {
	ID              string `gorm:"column:wca_id"`
	Name, CountryID string
	ISO2            string `gorm:"column:iso2"`
}

// All identifiers are constants or derived from the scoring package's fixed list.
func ratingColumns() []string {
	columns := make([]string, len(rating.Events))
	for i, event := range rating.Events {
		columns[i] = "event_" + event
	}
	return columns
}

func (b *ratingBuilder) prepare() error {
	b.singles = loadRankStats(b.db.Model(&types.RanksSingle{}))
	b.averages = loadRankStats(b.db.Model(&types.RanksAverage{}))
	b.participants = loadBlindParticipants(b.db)
	if len(b.singles) == 0 || b.averages == nil || b.participants == nil {
		return errors.New("incomplete WCA rank statistics")
	}
	majors := map[string][]string{}
	var known bool
	if err := b.db.Raw(`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='championships')`).Scan(&known).Error; err != nil {
		return err
	}
	if known {
		var rows []types.Championship
		if err := b.db.Select("competition_id, championship_type").Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			majors[r.CompetitionID] = append(majors[r.CompetitionID], r.ChampionshipType)
		}
	}
	var comps []struct {
		ID               string
		Year, Month, Day int
	}
	if err := b.db.Table("competitions").Select("id, year, month, day").Find(&comps).Error; err != nil {
		return err
	}
	b.calendar = make(rating.Calendar, len(comps))
	for _, c := range comps {
		kinds := majors[c.ID]
		if known && kinds == nil {
			kinds = []string{}
		}
		b.calendar.Add(c.ID, time.Date(c.Year, time.Month(c.Month), c.Day, 0, 0, 0, 0, time.UTC), kinds)
	}
	b.compressor, _ = zlib.NewWriterLevel(&b.buffer, zlib.BestSpeed)
	for _, stmt := range []string{
		`CREATE TABLE static_rating_scores_new (wca_id VARCHAR(10) PRIMARY KEY, name VARCHAR(255) NOT NULL, country_id VARCHAR(80) NOT NULL, iso2 CHAR(2) NOT NULL,
   overview DOUBLE NOT NULL, group_total DOUBLE NOT NULL, all_events DOUBLE NOT NULL, ` + strings.Join(ratingColumns(), " DOUBLE NOT NULL, ") + ` DOUBLE NOT NULL, KEY(country_id)) ENGINE=InnoDB`,
		`CREATE TABLE static_rating_details_new (wca_id VARCHAR(10) PRIMARY KEY, breakdown BLOB NOT NULL) ENGINE=InnoDB`,
		`CREATE TABLE static_rating_rank_cache_new (slot TINYINT PRIMARY KEY, selection VARCHAR(128) NOT NULL UNIQUE, touched DATETIME(6) NOT NULL) ENGINE=InnoDB`,
		`CREATE TABLE static_rating_custom_new (slot TINYINT NOT NULL, wca_id VARCHAR(10) NOT NULL, points DOUBLE NOT NULL,
   world_rank INT UNSIGNED NOT NULL, PRIMARY KEY (slot,wca_id), KEY worldwide (slot,world_rank,wca_id)) ENGINE=InnoDB`,
	} {
		if err := b.db.Exec(stmt).Error; err != nil {
			return err
		}
	}
	return nil
}

// A round has at most five attempts. Aggregate them in published order in the
// indexed lookup, so the wire and the worker only see one row per round.
func (b *ratingBuilder) history(ids []string, people map[string]*types.DiyRatingInput) error {
	rows, err := b.db.Raw(`SELECT r.person_id, r.id, r.competition_id, r.event_id, r.round_type_id, r.pos, r.best, r.average,
 COALESCE(r.regional_single_record,''), COALESCE(r.regional_average_record,''),
 COALESCE((SELECT GROUP_CONCAT(a.value ORDER BY a.attempt_number) FROM result_attempts a WHERE a.result_id=r.id),'')
 FROM results r WHERE r.person_id IN ?`, ids).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r types.DiyRatingResult
		var attempts string
		if err := rows.Scan(&r.PersonID, &r.ID, &r.CompetitionID, &r.EventID, &r.RoundTypeID, &r.Pos, &r.Best, &r.Average, &r.RegionalSingleRecord, &r.RegionalAverageRecord, &attempts); err != nil {
			return err
		}
		if attempts != "" {
			r.Attempts = make([]int64, 0, 5)
			for s := range strings.SplitSeq(attempts, ",") {
				v, err := strconv.ParseInt(s, 10, 64)
				if err != nil {
					return err
				}
				r.Attempts = append(r.Attempts, v)
			}
		}
		input := people[r.PersonID]
		input.Results = append(input.Results, r)
	}
	return rows.Err()
}

func (b *ratingBuilder) batch(batch []ratingPerson) (int, error) {
	people := make(map[string]*types.DiyRatingInput, len(batch))
	ids := make([]string, 0, len(batch))
	for _, person := range batch {
		if !IsRestrictedPlayer(person.ID) {
			ids = append(ids, person.ID)
			people[person.ID] = &types.DiyRatingInput{Records: make(map[string]map[string]types.DiyRatingPB)}
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if err := loadRatingPBs(b.db, ids, people, b.singles, b.averages, b.participants); err != nil {
		return 0, err
	}
	if err := b.history(ids, people); err != nil {
		return 0, err
	}
	scores := make([]any, 0, len(ids))
	details := make([]any, 0, len(ids))
	for _, p := range batch {
		input := people[p.ID]
		if input == nil {
			continue
		}
		report := rating.Calculate(input, b.calendar, b.today)
		row := []any{p.ID, p.Name, p.CountryID, p.ISO2, report.Overall, report.GroupOverall, report.EventOverall}
		for _, event := range report.Events {
			row = append(row, event.Points)
		}
		scores = append(scores, row)
		b.buffer.Reset()
		b.compressor.Reset(&b.buffer)
		if err := json.NewEncoder(b.compressor).Encode(report.Breakdown); err != nil {
			return 0, err
		}
		if err := b.compressor.Close(); err != nil {
			return 0, err
		}
		details = append(details, []any{p.ID, bytes.Clone(b.buffer.Bytes())})
	}
	values := strings.Repeat("?,", len(ids)-1) + "?"
	if err := b.db.Exec("INSERT INTO static_rating_scores_new VALUES "+values, scores...).Error; err != nil {
		return 0, err
	}
	return len(ids), b.db.Exec("INSERT INTO static_rating_details_new VALUES "+values, details...).Error
}

// Never put wca_id into the window: ties share a rank, with gaps. Only use the
// ID for stable pagination. Unrated people remain searchable at rank zero.
func buildRatingTable(db *gorm.DB, column string) error {
	table := "static_rating_rank_" + column + "_new"
	if err := db.Exec(`CREATE TABLE ` + table + ` ENGINE=InnoDB AS SELECT wca_id, country_id, points,
 IF(points>0,RANK() OVER (ORDER BY points DESC),0) AS world_rank,
 IF(points>0,RANK() OVER (PARTITION BY country_id ORDER BY points DESC),0) AS national_rank
 FROM (SELECT wca_id, country_id, ` + column + ` AS points FROM static_rating_scores_new) AS totals`).Error; err != nil {
		return err
	}
	return db.Exec(`ALTER TABLE ` + table + ` ADD PRIMARY KEY (wca_id), ADD KEY worldwide (world_rank,wca_id),
 ADD KEY national (country_id,national_rank,wca_id)`).Error
}

func buildRatingSnapshot(db *gorm.DB, day time.Time) (int, []string, error) {
	b := ratingBuilder{db: db, today: rating.Date(day)}
	if err := b.prepare(); err != nil {
		return 0, nil, err
	}
	last := ""
	n := 0
	for batch := 1; ; batch++ {
		var people []ratingPerson
		if err := db.Raw(`SELECT p.wca_id,p.name,p.country_id,COALESCE(c.iso2,'') AS iso2 FROM persons p
   LEFT JOIN countries c ON c.id=p.country_id WHERE p.sub_id=1 AND p.wca_id>? ORDER BY p.wca_id LIMIT ?`, last, ratingBatchSize).Scan(&people).Error; err != nil {
			return 0, nil, err
		}
		if len(people) == 0 {
			break
		}
		written, err := b.batch(people)
		if err != nil {
			return 0, nil, fmt.Errorf("rating batch %d: %w", batch, err)
		}
		n += written
		last = people[len(people)-1].ID
		if batch%50 == 0 || batch == 1 {
			log.Printf("WCA ratings: calculated %d players", n)
		}
	}
	if n == 0 {
		return 0, nil, errors.New("no players in WCA export")
	}
	for _, column := range ratingViews {
		if err := buildRatingTable(db, column); err != nil {
			return 0, nil, err
		}
	}
	events := slices.Clone(rating.Events)
	if b.singles["fto"].Total+b.singles["FTO"].Total+b.averages["fto"].Total+b.averages["FTO"].Total == 0 {
		events = slices.DeleteFunc(events, func(e string) bool { return e == "fto" })
	}
	return n, events, nil
}
