package wca

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/guojia99/cubing-pro/src/wca/rating"
	"gorm.io/gorm"
)

var ErrRatingsUnavailable = errors.New("WCA ratings unavailable")
var ErrRatingQuery = errors.New("invalid WCA rating query")

type RatingQuery struct {
	View    string   `form:"view,default=overview" json:"view"`
	Scope   string   `form:"scope,default=world" json:"scope"`
	Country string   `form:"country" json:"country,omitempty"`
	Search  string   `form:"q" json:"q,omitempty"`
	Page    int      `form:"page,default=1" json:"page"`
	Size    int      `form:"size,default=24" json:"size"`
	Events  []string `form:"-" json:"events"`
}

type RatingRow struct {
	Rank          int              `json:"rank"`
	ID            string           `json:"wca_id"`
	Name          string           `json:"name"`
	CountryID     string           `json:"country_id"`
	ISO2          string           `json:"country_iso2"`
	Points        float64          `json:"points"`
	Score         int              `json:"score"`
	DisplayPoints int              `json:"display_points"`
	Grade         string           `json:"grade"`
	Breakdown     rating.Breakdown `json:"breakdown"`
}

type RatingPage struct {
	RatingStatus
	RatingQuery
	Data  []RatingRow `json:"data"`
	Total int         `json:"total"`
}

func (q *RatingQuery) normalize(available []string) error {
	q.Search = strings.TrimSpace(q.Search)
	q.Country = strings.TrimSpace(q.Country)
	if ratingViews[q.View] == "" || (q.Scope != "world" && q.Scope != "country") ||
		(q.Scope == "country") != (q.Country != "") || utf8.RuneCountInString(q.Country) > 80 ||
		utf8.RuneCountInString(q.Search) > 32 || q.Page < 1 || q.Page > 1_000_000 || q.Size < 1 || q.Size > 50 {
		return ErrRatingQuery
	}
	if len(q.Events) == 0 {
		q.Events = []string{}
		if q.View == "allEvents" {
			q.Events = slices.Clone(available)
		}
		return nil
	}
	if q.View != "allEvents" || len(q.Events) < 3 || len(q.Events) > len(available) {
		return ErrRatingQuery
	}
	var ordered []string
	for _, id := range available {
		if slices.Contains(q.Events, id) {
			ordered = append(ordered, id)
		}
	}
	if len(ordered) != len(q.Events) {
		return ErrRatingQuery
	}
	q.Events = ordered
	return nil
}

func (w *wca) GetRatingRankings(ctx context.Context, q RatingQuery) (*RatingPage, error) {
	status, g, err := w.readGeneration()
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, ErrRatingsUnavailable
	}
	return queryRatingRankings(ctx, g, status, q)
}

func queryRatingRankings(ctx context.Context, g *ratingGeneration, status RatingStatus, q RatingQuery) (*RatingPage, error) {
	if err := q.normalize(status.AvailableEvents); err != nil {
		return nil, err
	}
	db := g.db.WithContext(ctx)
	if q.Country != "" {
		var country string
		if err := db.Raw("SELECT id FROM countries WHERE id=? OR iso2=? ORDER BY id=? DESC LIMIT 1", q.Country, q.Country, q.Country).Scan(&country).Error; err != nil {
			return nil, err
		}
		if country == "" {
			return nil, ErrRatingQuery
		}
		q.Country = country
	}
	page := &RatingPage{RatingQuery: q, RatingStatus: status, Data: []RatingRow{}}
	if q.View != "allEvents" || len(q.Events) == len(status.AvailableEvents) {
		return page, page.load(db, 0)
	}
	// Hold the same lock through the short page read so another instance cannot
	// reclaim this slot mid-query. Standard rankings never take this lock.
	err := withRatingLock(db, ratingCacheLock(g.WCA), 15, func(conn *gorm.DB) error {
		var slot int
		err := conn.Transaction(func(tx *gorm.DB) error {
			var err error
			slot, err = q.customSlot(tx)
			return err
		})
		if err != nil {
			return err
		}
		return page.load(conn, slot)
	})
	return page, err
}

const ratingCacheSlots = 8

// The sync job creates both cache tables. Replace a slot and its metadata in
// one transaction so an interrupted request cannot publish an incomplete rank.
func (q RatingQuery) customSlot(db *gorm.DB) (int, error) {
	var mask int
	var columns []string
	for i, event := range rating.Events {
		if slices.Contains(q.Events, event) {
			mask |= 1 << i
			columns = append(columns, "event_"+event)
		}
	}
	key := fmt.Sprintf("%x/%s/%s", mask, q.Scope, q.Country)
	var slots []struct {
		Slot      int
		Selection string
		Expired   bool
	}
	if err := db.Raw(`SELECT slot,selection,touched < UTC_TIMESTAMP(6) - INTERVAL 1 DAY AS expired FROM static_rating_rank_cache ORDER BY touched,slot`).Scan(&slots).Error; err != nil {
		return 0, err
	}
	var used [ratingCacheSlots + 1]bool
	hit := 0
	for _, s := range slots {
		if s.Slot < 1 || s.Slot > ratingCacheSlots {
			return 0, errors.New("invalid rating cache slot")
		}
		if s.Expired {
			if err := clearRatingSlot(db, s.Slot); err != nil {
				return 0, err
			}
			continue
		}
		used[s.Slot] = true
		if s.Selection == key {
			hit = s.Slot
		}
	}
	if hit > 0 {
		return hit, db.Exec("UPDATE static_rating_rank_cache SET touched=UTC_TIMESTAMP(6) WHERE slot=?", hit).Error
	}
	slot := 1
	for slot <= ratingCacheSlots && used[slot] {
		slot++
	}
	if slot > ratingCacheSlots {
		slot = slots[0].Slot
		if err := clearRatingSlot(db, slot); err != nil {
			return 0, err
		}
	}
	// Only fixed event column names enter the expression. Scope is applied
	// before ranking, unlike the name filter used for the final page.
	expr := fmt.Sprintf("(%s)/%d", strings.Join(columns, "+"), len(columns))
	filter := ""
	args := []any{slot}
	if q.Country != "" {
		filter = " WHERE country_id=?"
		args = append(args, q.Country)
	}
	if err := db.Exec(`INSERT INTO static_rating_custom (slot,wca_id,points,world_rank)
 SELECT ?,wca_id,points,IF(points>0,RANK() OVER (ORDER BY points DESC),0)
 FROM (SELECT wca_id,`+expr+` AS points FROM static_rating_scores`+filter+`) AS totals`, args...).Error; err != nil {
		return 0, err
	}
	return slot, db.Exec("INSERT INTO static_rating_rank_cache VALUES (?,?,UTC_TIMESTAMP(6))", slot, key).Error
}

func clearRatingSlot(db *gorm.DB, slot int) error {
	if err := db.Exec("DELETE FROM static_rating_custom WHERE slot=?", slot).Error; err != nil {
		return err
	}
	return db.Exec("DELETE FROM static_rating_rank_cache WHERE slot=?", slot).Error
}

var ratingID = regexp.MustCompile(`^[0-9]{4}[A-Za-z]{4}[0-9]{2}$`)

func (p *RatingPage) load(db *gorm.DB, slot int) error {
	column := "r.world_rank"
	table := "static_rating_rank_" + ratingViews[p.View]
	var filters []string
	var params []any
	if slot > 0 {
		table = "static_rating_custom"
		filters = append(filters, "r.slot=?")
		params = append(params, slot)
	} else if p.Scope == "country" {
		column = "r.national_rank"
		filters = append(filters, "r.country_id=?")
		params = append(params, p.Country)
	}
	from := " FROM " + table + " r"
	order := column + ",r.wca_id"
	if ratingID.MatchString(p.Search) {
		filters = append(filters, "r.wca_id=?")
		params = append(params, strings.ToUpper(p.Search))
	} else if p.Search != "" {
		// LOCATE treats percent signs and underscores literally. Filter the published
		// ranks, never the set of people entering the rank window.
		from += " JOIN static_rating_scores s ON s.wca_id=r.wca_id"
		filters = append(filters, "(LOCATE(?,s.name)>0 OR LOCATE(?,s.wca_id)>0)")
		params = append(params, p.Search, p.Search)
		order = "(" + column + "=0)," + order
	} else {
		filters = append(filters, column+">0")
	}
	from += " WHERE " + strings.Join(filters, " AND ")
	if err := db.Raw("SELECT COUNT(*)"+from, params...).Scan(&p.Total).Error; err != nil {
		return err
	}
	if (p.Page-1)*p.Size >= p.Total {
		return nil
	}
	// Sort only keys. Fetch the compressed breakdown for the requested page once.
	sql := `SELECT page.position,page.points,s.wca_id,s.name,s.country_id,s.iso2,d.breakdown FROM
 (SELECT r.wca_id,r.points,` + column + ` AS position` + from + ` ORDER BY ` + order + ` LIMIT ? OFFSET ?) page
 JOIN static_rating_scores s ON s.wca_id=page.wca_id JOIN static_rating_details d ON d.wca_id=page.wca_id
 ORDER BY (page.position=0),page.position,s.wca_id`
	rows, err := db.Raw(sql, append(params, p.Size, (p.Page-1)*p.Size)...).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r RatingRow
		var data []byte
		if err := rows.Scan(&r.Rank, &r.Points, &r.ID, &r.Name, &r.CountryID, &r.ISO2, &data); err != nil {
			return err
		}
		reader, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return err
		}
		err = json.NewDecoder(reader).Decode(&r.Breakdown)
		reader.Close()
		if err != nil {
			return err
		}
		r.Score = rating.Score(r.Points)
		r.Grade = rating.Grade(r.Points)
		r.DisplayPoints = rating.Display(r.Points)
		if slot > 0 {
			r.Breakdown.Events = slices.DeleteFunc(r.Breakdown.Events, func(a rating.Axis) bool { return !slices.Contains(p.Events, a.Key) })
		}
		p.Data = append(p.Data, r)
	}
	return rows.Err()
}
