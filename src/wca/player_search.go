package wca

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

// A full year and name code narrow the indexed lookup to a single ID family.
var playerIDPrefix = regexp.MustCompile(`^[0-9]{4}[A-Z]{4}[A-Z0-9]{0,2}$`)

type searchablePerson struct {
	types.Person
	lowerName string
}

// Each WCA database is an immutable snapshot. Fold names once per snapshot.
type playerSearchCache struct {
	mu     sync.Mutex
	db     *gorm.DB
	people []searchablePerson
}

func (c *playerSearchCache) forDB(ctx context.Context, db *gorm.DB) ([]searchablePerson, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.db == db {
		return c.people, nil
	}
	// Typing another character cancels the HTTP request, but the next search
	// still needs this same snapshot. Bound its load independently.
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	var people []searchablePerson
	if err := db.WithContext(loadCtx).Where("sub_id = 1").Order("wca_id").Find(&people).Error; err != nil {
		return nil, err
	}
	for i := range people {
		people[i].lowerName = strings.ToLower(people[i].Name)
	}
	c.db, c.people = db, people
	return people, ctx.Err()
}

// A zero size preserves the original, unpaginated search endpoint.
func (w *wca) SearchPlayers(ctx context.Context, query string, page, size int) ([]types.Person, int, error) {
	query = strings.TrimSpace(query)
	out := make([]types.Person, 0)
	if query == "" {
		return out, 0, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, 0, errors.New("WCA database unavailable")
	}

	id, name := strings.ToUpper(query), strings.ToLower(query)
	byID := playerIDPrefix.MatchString(id)
	var people []searchablePerson
	var err error
	if byID {
		q := db.WithContext(ctx).Where("sub_id = 1")
		if len(id) == 10 {
			q = q.Where("wca_id = ?", id)
		} else {
			q = q.Where("wca_id LIKE ?", id+"%")
		}
		err = q.Order("wca_id").Find(&people).Error
	} else {
		people, err = w.playerSearch.forDB(ctx, db)
	}
	if err != nil {
		return nil, 0, err
	}

	total := 0
	for i := range people {
		p := &people[i]
		if !byID && !strings.Contains(p.WcaID, id) && !strings.Contains(p.lowerName, name) {
			continue
		}
		if size == 0 || total/size == page-1 {
			out = append(out, p.Person)
		}
		total++
	}
	if len(out) > 0 {
		countries := w.GetAllCountry()
		for i := range out {
			out[i].Iso2 = countries[out[i].CountryID].ISO2
		}
	}
	return out, total, nil
}
