package algs

import (
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/guojia99/cubing-pro/src/internel/database/model/formula"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
)

func TestCSPCorrectionsOnExistingCatalog(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&formula.FormulaClass{}, &formula.FormulaSet{}, &formula.FormulaGroup{}, &formula.FormulaCase{}, &formula.FormulaSolution{}); err != nil {
		t.Fatal(err)
	}
	files, err := ReadTrainerFiles(filepath.Join("..", "..", "..", "build", "Algs", "algs", "sq1", "csp"))
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a database imported before the corrections, without trainer files on restart.
	if err := importClass(db, "sq1", 0, *fileAlgToAlgorithmClass("CSP", files)); err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, ""); err != nil {
		t.Fatal(err)
	}
	catalog, err := ReadClass(db, "sq1", "CSP")
	if err != nil {
		t.Fatal(err)
	}
	var corrected, total int
	for _, group := range catalog.Sets[0].AlgorithmGroups {
		for _, c := range group.Algorithms {
			for i, moves := range c.Algs {
				total++
				id := *c.SolutionIDs[i]
				if expected, ok := cspCorrections[id]; ok {
					corrected++
					if moves != expected {
						t.Errorf("%s: got %q, want %q", c.Name, moves, expected)
					}
				}
				if !strings.HasPrefix(group.Name, strconv.Itoa(strings.Count(moves, "/"))+" Slice") {
					t.Errorf("%s: %q does not match %s", c.Name, moves, group.Name)
				}
			}
		}
	}
	if corrected != 7 || total != 201 {
		t.Fatalf("corrected %d solutions out of %d", corrected, total)
	}
	// An editor can change a corrected solution while keeping its public ID.
	if err := db.Model(&formula.FormulaSolution{}).Where("id = ?", parallel321Even).Update("moves", "-3,6 / -1,4 / 2,0 / -2,-1 / 3,3 /").Error; err != nil {
		t.Fatal(err)
	}
	before, err := ReadClass(db, "sq1", "CSP")
	if err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, ""); err != nil {
		t.Fatal(err)
	}
	after, err := ReadClass(db, "sq1", "CSP")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("restarting changed the edited CSP catalog: %v", err)
	}
}
