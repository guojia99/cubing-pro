package algs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/guojia99/cubing-pro/src/internel/database/model/formula"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The source key is used once, at import. Display text and positions can then
// change in MySQL without changing links, selections or discussion targets.
func catalogID(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(h, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// InitCatalog applies errata to both new imports and previously populated databases.
func InitCatalog(db *gorm.DB, trainerPath string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if trainerPath != "" {
			if err := importCatalog(tx, trainerPath); err != nil {
				return err
			}
		}
		return migrateCSP(tx)
	})
}

func importCatalog(tx *gorm.DB, trainerPath string) error {
	importState := formula.FormulaCatalogImport{ID: 1}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&importState).Error; err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&importState, 1).Error; err != nil {
		return err
	}
	if importState.Complete {
		return importCatalogAdditions(tx, trainerPath)
	}
	catalog, err := loadStatic(trainerPath)
	if err != nil {
		return err
	}
	for _, cube := range CubeKeyList {
		for pos, class := range catalog[cube].ClassList {
			// New installations also retain the public IDs of historical links.
			if cube == "sq1" && class.Name == "CSP" {
				legacy, err := cspSnapshot(true)
				if err != nil {
					return err
				}
				class = *legacy
			}
			if err := importClass(tx, cube, pos, class); err != nil {
				return fmt.Errorf("import %s/%s: %w", cube, class.Name, err)
			}
		}
	}
	return tx.Model(&importState).Update("complete", true).Error
}

// The import row is locked by importCatalog. Match both the original ID and
// the current name so that a renamed class or a manually added one is kept.
func importCatalogAdditions(tx *gorm.DB, trainerPath string) error {
	var rows []formula.FormulaClass
	if err := tx.Find(&rows).Error; err != nil {
		return err
	}
	existing := make(map[string]bool, len(rows))
	next := make(map[string]int)
	for _, row := range rows {
		existing[row.ID] = true
		existing[catalogID(row.Cube, row.Name)] = true
		next[row.Cube] = max(next[row.Cube], row.Position+1)
	}
	catalog, err := loadCatalog(trainerPath, func(cube, name string) bool {
		return !existing[catalogID(cube, name)]
	})
	if err != nil {
		return err
	}
	for _, cube := range CubeKeyList {
		for _, class := range catalog[cube].ClassList {
			if err := importClass(tx, cube, next[cube], class); err != nil {
				return fmt.Errorf("import %s/%s: %w", cube, class.Name, err)
			}
			next[cube]++
		}
	}
	return nil
}

func importClass(tx *gorm.DB, cube string, position int, class AlgorithmClass) error {
	row := formula.FormulaClass{ID: catalogID(cube, class.Name), Cube: cube, Name: class.Name, Position: position}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	return importSets(tx, row, class)
}

func importSets(tx *gorm.DB, row formula.FormulaClass, class AlgorithmClass) error {
	var sets []formula.FormulaSet
	var groups []formula.FormulaGroup
	var cases []formula.FormulaCase
	var solutions []formula.FormulaSolution
	for si, set := range class.Sets {
		setID := catalogID(row.ID, set.Name)
		if class.Revision != "" {
			setID = catalogID(row.ID, set.Name, class.Revision)
		}
		class.Sets[si].SetID = setID
		sets = append(sets, formula.FormulaSet{ID: setID, ClassID: row.ID, Name: set.Name, Revision: class.Revision, Position: si})
		for gi := range set.AlgorithmGroups {
			group := &set.AlgorithmGroups[gi]
			group.GroupID = catalogID(setID, group.Name)
			groups = append(groups, formula.FormulaGroup{ID: group.GroupID, SetID: setID, Name: group.Name, Position: gi})
			for ci := range group.Algorithms {
				a := &group.Algorithms[ci]
				if class.Revision == CSPRevision && (a.CSPCaseNumber == 0 || len(a.Algs) == 0 || len(a.SolutionZ2) != len(a.Algs) || len(a.Scrambles) != len(a.Algs)) {
					return fmt.Errorf("incomplete CSP case %q", a.Name)
				}
				c, caseSolutions := importCase(a, group.GroupID, ci)
				cases = append(cases, c)
				solutions = append(solutions, caseSolutions...)
			}
		}
	}
	if err := insertRows(tx, sets); err != nil {
		return err
	}
	if err := insertRows(tx, groups); err != nil {
		return err
	}
	if err := insertRows(tx, cases); err != nil {
		return err
	}
	if err := insertRows(tx, solutions); err != nil {
		return err
	}
	loaded, err := ReadClass(tx, row.Cube, class.Name)
	if err != nil {
		return err
	}
	expected, err := json.Marshal(class)
	if err != nil {
		return err
	}
	actual, err := json.Marshal(loaded)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("database round trip changed the catalog")
	}
	return nil
}

func importCase(alg *Algorithm, groupID string, position int) (formula.FormulaCase, []formula.FormulaSolution) {
	alg.CaseID = catalogID(groupID, alg.sourceKey)
	if alg.CSPCaseNumber != 0 {
		alg.CaseID = catalogID("sq1", CSPRevision, fmt.Sprint(alg.CSPCaseNumber), alg.Parity)
	}
	alg.SolutionIDs = make([]*string, len(alg.Algs))
	occurrences := make(map[string]int)
	solutions := make([]formula.FormulaSolution, len(alg.Algs))
	for i, moves := range alg.Algs {
		var id string
		switch {
		case alg.CSPCaseNumber != 0:
			id = catalogID(alg.CaseID, strings.Join(strings.Fields(moves), ""), fmt.Sprint(alg.SolutionZ2[i]))
		case moves == "":
			// Empty positions have an internal row ID but no public solution ID.
			id = catalogID(alg.CaseID, "", fmt.Sprint(i))
		case occurrences[moves] == 0:
			id = catalogID(alg.CaseID, moves)
		default:
			id = catalogID(alg.CaseID, moves, fmt.Sprint(occurrences[moves]))
		}
		solutions[i] = formula.FormulaSolution{ID: id, CaseID: alg.CaseID, Position: i, Moves: moves}
		if alg.CSPCaseNumber != 0 {
			solutions[i].Z2, solutions[i].Setup = alg.SolutionZ2[i], alg.Scrambles[i]
		}
		if moves != "" {
			alg.SolutionIDs[i] = &solutions[i].ID
			occurrences[moves]++
		}
	}
	c := formula.FormulaCase{
		ID: alg.CaseID, GroupID: groupID, Name: alg.Name, Position: position,
		Scrambles: alg.Scrambles, CSPCaseNumber: alg.CSPCaseNumber, Parity: alg.Parity,
	}
	if alg.CSPCaseNumber != 0 {
		c.Scrambles = nil // Each setup follows its solution when the list is reordered.
	}
	return c, solutions
}

func insertRows[T any](db *gorm.DB, rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	return db.Omit(clause.Associations).CreateInBatches(rows, 100).Error
}

func ReadClass(db *gorm.DB, cube, class string) (*AlgorithmClass, error) {
	return ReadClassRevision(db, cube, class, false)
}

func ReadClassRevision(db *gorm.DB, cube, class string, legacy bool) (*AlgorithmClass, error) {
	var row formula.FormulaClass
	inOrder := func(q *gorm.DB) *gorm.DB { return q.Order("position") }
	err := db.Preload("Sets", func(q *gorm.DB) *gorm.DB {
		if legacy {
			return inOrder(q).Where("revision = ?", "legacy")
		}
		return inOrder(q).Where("revision <> ?", "legacy")
	}).Preload("Sets.Groups", inOrder).Preload("Sets.Groups.Cases", inOrder).
		Preload("Sets.Groups.Cases.Solutions", inOrder).
		Where(&formula.FormulaClass{Cube: cube, Name: class}).First(&row).Error
	if err != nil {
		return nil, err
	}
	if row.Cube != cube || row.Name != class || (legacy && len(row.Sets) == 0) {
		return nil, gorm.ErrRecordNotFound
	}
	result := &AlgorithmClass{Name: row.Name, Sets: []AlgorithmSet{}, SetKeys: []string{}}
	for _, set := range row.Sets {
		result.Revision = set.Revision
		s := AlgorithmSet{SetID: set.ID, Name: set.Name, AlgorithmGroups: []AlgorithmGroup{}, GroupsKeys: []string{}}
		for _, group := range set.Groups {
			g := AlgorithmGroup{GroupID: group.ID, Name: group.Name, Algorithms: []Algorithm{}}
			for _, c := range group.Cases {
				g.Algorithms = append(g.Algorithms, catalogAlgorithm(&c))
			}
			s.AlgorithmGroups = append(s.AlgorithmGroups, g)
			s.GroupsKeys = append(s.GroupsKeys, g.Name)
		}
		result.Sets = append(result.Sets, s)
		result.SetKeys = append(result.SetKeys, s.Name)
	}
	return result, nil
}

func catalogAlgorithm(c *formula.FormulaCase) Algorithm {
	a := Algorithm{
		CaseID: c.ID, Name: c.Name, Scrambles: c.Scrambles,
		Algs: make([]string, len(c.Solutions)), SolutionIDs: make([]*string, len(c.Solutions)),
	}
	if c.CSPCaseNumber != 0 {
		a.CSPCaseNumber, a.Parity = c.CSPCaseNumber, c.Parity
		a.SolutionZ2 = make([]bool, len(c.Solutions))
		a.Scrambles = make([]string, len(c.Solutions))
	}
	for i := range c.Solutions {
		sol := &c.Solutions[i]
		a.Algs[i] = sol.Moves
		if c.CSPCaseNumber != 0 {
			a.SolutionZ2[i], a.Scrambles[i] = sol.Z2, sol.Setup
		}
		if sol.Moves != "" {
			a.SolutionIDs[i] = &sol.ID
		}
	}
	return a
}
