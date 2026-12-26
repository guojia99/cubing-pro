package wca

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/guojia99/cubing-pro/src/wca/rating"
	"gorm.io/gorm"
)

const ratingCacheSlots = 8

// Each published snapshot shares one read-only score matrix. Its row number
// also gives the WCA ID order used to break ties across page boundaries.
type customRatings struct {
	ids       []string
	points    []float64
	countries map[string][]uint32

	mu       sync.Mutex
	recent   []*customRanking
	builders chan struct{}
}

type customRanking struct {
	events  []string
	country string
	columns []int
	ready   chan struct{}
	rows    []customRank
	total   int // positive scores only, unranked players remain searchable
}

type customRank struct {
	points float64
	person uint32
	rank   uint32
}

func (g *ratingGeneration) customScores(db *gorm.DB, count int) (*customRatings, error) {
	g.customMu.Lock()
	defer g.customMu.Unlock()
	if g.custom != nil {
		return g.custom, nil
	}
	// Read at most one extra row to detect a mismatch with the manifest.
	rows, err := db.Raw("SELECT wca_id,country_id,"+strings.Join(ratingColumns(), ",")+
		" FROM static_rating_scores ORDER BY wca_id LIMIT ?", count+1).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	s := &customRatings{
		ids:       make([]string, count),
		points:    make([]float64, count*len(rating.Events)),
		countries: make(map[string][]uint32),
		builders:  make(chan struct{}, 2),
	}
	var id, country string
	values := make([]float64, len(rating.Events))
	args := []any{&id, &country}
	for i := range values {
		args = append(args, &values[i])
	}
	n := 0
	for rows.Next() {
		if n == count {
			return nil, fmt.Errorf("rating snapshot has more than %d players", count)
		}
		if err := rows.Scan(args...); err != nil {
			return nil, err
		}
		s.ids[n] = id
		s.countries[country] = append(s.countries[country], uint32(n))
		copy(s.points[n*len(values):], values)
		n++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if n != count {
		return nil, fmt.Errorf("rating snapshot has %d players, expected %d", n, count)
	}
	g.custom = s
	return s, nil
}

// Page and search only filter the result. The query already has canonical
// event order and country ID. Eviction never mutates a ranking in use.
func (s *customRatings) entry(q RatingQuery, insert *customRanking) *customRanking {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.recent {
		if r.country == q.Country && slices.Equal(r.events, q.Events) {
			copy(s.recent[1:i+1], s.recent[:i])
			s.recent[0] = r
			return r
		}
	}
	if insert != nil {
		if len(s.recent) == ratingCacheSlots {
			s.recent = s.recent[:ratingCacheSlots-1]
		}
		s.recent = slices.Insert(s.recent, 0, insert)
	}
	return insert
}

func (s *customRatings) ranking(ctx context.Context, q RatingQuery) (*customRanking, error) {
	r := s.entry(q, nil)
	if r == nil {
		// Bound work on misses without making hits queue behind other builds.
		select {
		case s.builders <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		// A concurrent request may have started this combination while we waited.
		next := &customRanking{events: slices.Clone(q.Events), country: q.Country, ready: make(chan struct{})}
		r = s.entry(q, next)
		if r == next {
			s.rank(r)
			close(r.ready)
		}
		<-s.builders
	}
	select {
	case <-r.ready:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *customRatings) score(person uint32, columns []int) customRank {
	base := int(person) * len(rating.Events)
	var sum float64
	for _, col := range columns {
		sum += s.points[base+col]
	}
	return customRank{person: person, points: sum / float64(len(columns))}
}

func compareCustomRanks(a, b customRank) int {
	if a.points != b.points {
		return cmp.Compare(b.points, a.points)
	}
	return cmp.Compare(a.person, b.person)
}

func (s *customRatings) rank(r *customRanking) {
	for i, id := range rating.Events {
		if slices.Contains(r.events, id) {
			r.columns = append(r.columns, i)
		}
	}
	if r.country == "" {
		r.rows = make([]customRank, len(s.ids))
		for i := range r.rows {
			r.rows[i] = s.score(uint32(i), r.columns)
		}
	} else {
		people := s.countries[r.country]
		r.rows = make([]customRank, len(people))
		for i, person := range people {
			r.rows[i] = s.score(person, r.columns)
		}
	}
	slices.SortFunc(r.rows, compareCustomRanks)
	// Match RANK() over the unrounded means, including gaps after ties.
	var position uint32
	for i, row := range r.rows {
		if row.points == 0 {
			break
		}
		if i == 0 || row.points != r.rows[i-1].points {
			position = uint32(i + 1)
		}
		r.rows[i].rank = position
		r.total++
	}
}

func (p *RatingPage) customPage(db *gorm.DB, s *customRatings, r *customRanking) ([]customRank, error) {
	offset := (p.Page - 1) * p.Size
	if p.Search == "" {
		p.Total = r.total
		return r.rows[min(offset, r.total):min(offset+p.Size, r.total)], nil
	}
	if ratingID.MatchString(p.Search) {
		// Find the WCA ID and then its exact position in this scope, even at rank zero.
		person, found := slices.BinarySearch(s.ids, strings.ToUpper(p.Search))
		if found {
			i, ok := slices.BinarySearchFunc(r.rows, s.score(uint32(person), r.columns), compareCustomRanks)
			if ok {
				p.Total = 1
				if offset == 0 {
					return r.rows[i : i+1], nil
				}
			}
		}
		return nil, nil
	}
	// Keep MySQL's collation and literal substring semantics. A bitmap avoids
	// retaining an ID string and hash entry per match for broad searches.
	query := db.Table("static_rating_scores").Select("wca_id").Where("(LOCATE(?, name)>0 OR LOCATE(?, wca_id)>0)", p.Search, p.Search)
	if p.Country != "" {
		query = query.Where("country_id=?", p.Country)
	}
	rows, err := query.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make([]bool, len(s.ids))
	var id string
	for rows.Next() {
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if i, found := slices.BinarySearch(s.ids, id); found {
			matches[i] = true
			p.Total++
		}
	}
	if err := rows.Err(); err != nil || offset >= p.Total {
		return nil, err
	}
	var page []customRank
	for _, row := range r.rows {
		if !matches[row.person] {
			continue
		}
		if offset > 0 {
			offset--
			continue
		}
		page = append(page, row)
		if len(page) == p.Size {
			break
		}
	}
	return page, nil
}

func (p *RatingPage) loadCustom(db *gorm.DB, g *ratingGeneration) error {
	s, err := g.customScores(db, p.RowCount)
	if err != nil {
		return err
	}
	r, err := s.ranking(db.Statement.Context, p.RatingQuery)
	if err != nil {
		return err
	}
	page, err := p.customPage(db, s, r)
	if err != nil || len(page) == 0 {
		return err
	}
	ids := make([]string, len(page))
	positions := make(map[string]int, len(page))
	p.Data = make([]RatingRow, len(page))
	for i, row := range page {
		ids[i] = s.ids[row.person]
		positions[ids[i]] = i
		p.Data[i] = RatingRow{Rank: int(row.rank), ID: ids[i], Points: row.points}
	}
	rows, err := db.Raw(`SELECT s.wca_id,s.name,s.country_id,s.iso2,d.breakdown FROM static_rating_scores s
 JOIN static_rating_details d ON d.wca_id=s.wca_id WHERE s.wca_id IN ?`, ids).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, country, iso string
		var data []byte
		if err := rows.Scan(&id, &name, &country, &iso, &data); err != nil {
			return err
		}
		row := &p.Data[positions[id]]
		row.Name, row.CountryID, row.ISO2 = name, country, iso
		if err := row.decode(data); err != nil {
			return err
		}
		row.Breakdown.Events = slices.DeleteFunc(row.Breakdown.Events, func(a rating.Axis) bool { return !slices.Contains(p.Events, a.Key) })
		delete(positions, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(positions) != 0 {
		return ErrRatingsUnavailable
	}
	return nil
}
