package algs

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/guojia99/cubing-pro/src/internel/database/model/formula"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"gorm.io/gorm"
)

func existingCSP(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&formula.FormulaClass{}, &formula.FormulaSet{}, &formula.FormulaGroup{}, &formula.FormulaCase{}, &formula.FormulaSolution{}); err != nil {
		t.Fatal(err)
	}
	files, err := cspSnapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a database imported before the corrections, without trainer files on restart.
	if err := importClass(db, "sq1", 0, *files); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCSPCorrectionsOnExistingCatalog(t *testing.T) {
	db := existingCSP(t)
	if err := InitCatalog(db, ""); err != nil {
		t.Fatal(err)
	}
	catalog, err := ReadClassRevision(db, "sq1", "CSP", true)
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
	before, err := ReadClassRevision(db, "sq1", "CSP", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, ""); err != nil {
		t.Fatal(err)
	}
	after, err := ReadClassRevision(db, "sq1", "CSP", true)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("restarting changed the edited CSP catalog: %v", err)
	}
}

func TestCSPUpgradeRollbackAndRetry(t *testing.T) {
	db := existingCSP(t)
	const edited = "-3,6 / -1,4 / 2,0 / -2,-1 / 3,3 /"
	if err := db.Model(&formula.FormulaSolution{}).Where("id = ?", parallel321Even).Update("moves", edited).Error; err != nil {
		t.Fatal(err)
	}
	before, err := ReadClass(db, "sq1", "CSP")
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("failed to insert CSP solutions")
	const name = "test:csp_rollback"
	if err := db.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "formula_solutions" {
			tx.AddError(injected)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, ""); !errors.Is(err, injected) {
		t.Fatalf("want injected error, got %v", err)
	}
	if err := db.Callback().Create().Remove(name); err != nil {
		t.Fatal(err)
	}
	after, err := ReadClass(db, "sq1", "CSP")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("partial CSP upgrade: %v", err)
	}
	if err := InitCatalog(db, ""); err != nil {
		t.Fatal(err)
	}
	var solution formula.FormulaSolution
	if err := db.Where("id = ?", parallel321Even).First(&solution).Error; err != nil || solution.Moves != edited {
		t.Fatalf("upgrade lost an old edit: %v", err)
	}
	active, err := ReadClass(db, "sq1", "CSP")
	if err != nil || active.Revision != CSPRevision || len(active.Sets) != 1 {
		t.Fatalf("new revision: %v", err)
	}
	branches, ids := map[string]bool{}, map[string]bool{}
	flipped := 0
	for _, group := range active.Sets[0].AlgorithmGroups {
		for _, c := range group.Algorithms {
			key := fmt.Sprintf("%d/%s", c.CSPCaseNumber, c.Parity)
			if branches[key] || c.CSPCaseNumber < 1 || c.CSPCaseNumber > 90 || (c.Parity != "Odd" && c.Parity != "Even") {
				t.Fatalf("unexpected branch %s", key)
			}
			branches[key] = true
			shortest := 100
			for i, moves := range c.Algs {
				shortest = min(shortest, strings.Count(moves, "/"))
				id := *c.SolutionIDs[i]
				if ids[id] || len(id) != 16 || c.Scrambles[i] == "" {
					t.Fatalf("bad solution %s", id)
				}
				ids[id] = true
				if c.SolutionZ2[i] {
					flipped++
				}
			}
			if !strings.HasPrefix(group.Name, strconv.Itoa(shortest)+" Slice") {
				t.Fatalf("wrong group for %s", c.Name)
			}
		}
	}
	if len(branches) != 180 || len(ids) != 397 || flipped != 163 {
		t.Fatalf("got %d branches, %d solutions, %d z2", len(branches), len(ids), flipped)
	}
	if err := InitCatalog(db, ""); err != nil {
		t.Fatal(err)
	}
	restarted, err := ReadClass(db, "sq1", "CSP")
	if err != nil || !reflect.DeepEqual(active, restarted) {
		t.Fatalf("CSP changed on restart: %v", err)
	}
}
