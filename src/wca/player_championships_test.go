package wca

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

func TestPlayerChampionships(t *testing.T) {
	db := openRankDB(t)
	if err := db.AutoMigrate(&types.Result{}, &types.Competition{}, &types.Country{}, &types.Championship{}); err != nil {
		t.Fatal(err)
	}
	for _, rows := range []any{
		&[]types.Result{
			{PersonID: "player", CompetitionID: "major"}, {PersonID: "player", CompetitionID: "major"},
			{PersonID: "player", CompetitionID: "open"}, {PersonID: "other", CompetitionID: "elsewhere"},
		},
		&[]types.Competition{{ID: "major", EndYear: 2025}, {ID: "open", EndYear: 2024}, {ID: "elsewhere"}},
		&[]types.Championship{
			{CompetitionID: "major", ChampionshipType: "US"}, {CompetitionID: "major", ChampionshipType: "_North America"},
			{CompetitionID: "elsewhere", ChampionshipType: "world"},
		},
	} {
		if err := db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := &wca{db: db}
	comps, err := w.GetPersonCompetition("player")
	if err != nil || len(comps) != 2 || comps[0].ID != "open" || comps[1].ID != "major" ||
		!slices.Equal(comps[1].ChampionshipTypes, []string{"US", "_North America"}) {
		t.Fatalf("unexpected competitions: %+v, %v", comps, err)
	}
	data, err := json.Marshal(comps[0])
	if err != nil || !strings.Contains(string(data), `"championship_types":[]`) {
		t.Fatalf("ordinary competition: %s, %v", data, err)
	}
	if err := db.Migrator().DropTable(&types.Championship{}); err != nil {
		t.Fatal(err)
	}
	comps, err = w.GetPersonCompetition("player")
	if err != nil || len(comps) != 2 || comps[0].ChampionshipTypes != nil {
		t.Fatalf("unavailable championships: %+v, %v", comps, err)
	}
}
