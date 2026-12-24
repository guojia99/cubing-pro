package wca

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
	"github.com/patrickmn/go-cache"
	"gorm.io/gorm"
)

func TestSearchPlayers(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&types.Country{ID: "China", ISO2: "CN"}).Error; err != nil {
		t.Fatal(err)
	}
	const a, b, c = "2018GUOZ01", "2018GUOZ02", "2018GUOZ10"
	if err := db.Create(&[]types.Person{
		{WcaID: b, SubID: 1, Name: "Bo Guo (郭博)", CountryID: "China"},
		{WcaID: a, SubID: 2, Name: "Previous"},
		{WcaID: c, SubID: 1, Name: "Li Guo (郭丽)", CountryID: "China"},
		{WcaID: a, SubID: 1, Name: "An Guo (郭安)", CountryID: "China"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	w := &wca{db: db, cache: cache.New(cache.NoExpiration, 0)}
	for _, tc := range []struct {
		query             string
		page, size, total int
		ids               []string
	}{
		{" ", 0, 0, 0, nil},
		{"2018guoz0x", 1, 10, 0, nil},
		{" 2018guoz01 ", 0, 0, 1, []string{a}},
		{"2018guoz0", 0, 0, 2, []string{a, b}},
		{"2018GUOZ", 2, 2, 3, []string{c}},
		{"2018GUOZ", 3, 2, 3, nil},
		{"GUoZ", 1, 1, 3, []string{a}},
		{"郭", 2, 1, 3, []string{b}},
		{" GUO ", 0, 0, 3, []string{a, b, c}},
		{"bO gUo", 1, 10, 1, []string{b}},
		{"Previous", 0, 0, 0, nil},
		{"%", 0, 0, 0, nil},
	} {
		people, total, err := w.SearchPlayers(t.Context(), tc.query, tc.page, tc.size)
		var ids []string
		for _, person := range people {
			ids = append(ids, person.WcaID)
			if person.SubID != 1 || person.Iso2 != "CN" {
				t.Fatalf("bad search record: %+v", person)
			}
		}
		if err != nil || people == nil || total != tc.total || !slices.Equal(ids, tc.ids) {
			t.Errorf("query %q page %d: %#v, total %d, error %v", tc.query, tc.page, people, total, err)
		}
	}
	// A database swap must invalidate the folded names.
	w.db = openRankDB(t)
	if err := w.db.AutoMigrate(&types.Person{}); err != nil {
		t.Fatal(err)
	}
	if people, total, err := w.SearchPlayers(t.Context(), "郭", 1, 10); err != nil || people == nil || total != 0 {
		t.Fatalf("stale search after sync: %+v, %v", people, err)
	}
	w.db = nil
	if _, _, err := w.SearchPlayers(t.Context(), "郭", 1, 10); err == nil {
		t.Fatal("database unavailable must not be treated as zero matches")
	}
}

func TestSearchPlayersCanceledWarmup(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Person{}, &types.Country{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&types.Person{WcaID: "2018GUOZ01", SubID: 1, Name: "An Guo"}).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	loads := 0
	if err := db.Callback().Query().Before("gorm:query").Register("test:cancel_search", func(q *gorm.DB) {
		if q.Statement.Table == "persons" {
			loads++
			cancel()
		}
	}); err != nil {
		t.Fatal(err)
	}
	w := &wca{db: db, cache: cache.New(cache.NoExpiration, 0)}
	if _, _, err := w.SearchPlayers(ctx, "gu", 1, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled search, got %v", err)
	}
	if _, total, err := w.SearchPlayers(t.Context(), "guo", 1, 10); err != nil || total != 1 || loads != 1 {
		t.Fatalf("expected a shared load, got %d loads, %d matches, error %v", loads, total, err)
	}
}
