package algs

import (
	"encoding/json"
	"fmt"

	"github.com/guojia99/cubing-pro/build/Algs/algs/sq1/csp"
	"github.com/guojia99/cubing-pro/src/internel/database/model/formula"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const CSPRevision = "squango-matt-v1"

func cspSnapshot(legacy bool) (*AlgorithmClass, error) {
	var data AlgorithmConfigWithTrainer
	read := func(name string, dest any) error {
		raw, err := csp.Files.ReadFile(name)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, dest)
	}
	if legacy {
		if err := read("legacy.json", &data); err != nil {
			return nil, err
		}
	} else {
		for file, dest := range map[string]any{algsInfoFile: &data.AlgsInfo, algsetsInfoFile: &data.AlgsetsInfo, algGroupFile: &data.GroupsInfo, algScramblesInfoFile: &data.Scrambles} {
			if err := read(file, dest); err != nil {
				return nil, err
			}
		}
		data.SetKeys = []string{"Cubeshape Parity"}
		if len(data.AlgsInfo) != 180 || len(data.AlgsetsInfo[data.SetKeys[0]]) != 8 {
			return nil, fmt.Errorf("incomplete %s catalog", CSPRevision)
		}
	}
	return fileAlgToAlgorithmClass("CSP", &data), nil
}

// The class row serializes upgrades even when the initial trainer import is disabled.
// Keep all old foreign keys intact for forum posts and exact solution links.
func migrateCSP(tx *gorm.DB) error {
	var class formula.FormulaClass
	lock := clause.Locking{Strength: "UPDATE"}
	result := tx.Clauses(lock).Where(&formula.FormulaClass{Cube: "sq1", Name: "CSP"}).Limit(1).Find(&class)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	var current formula.FormulaSet
	result = tx.Clauses(lock).Where("class_id = ? AND revision = ?", class.ID, CSPRevision).Limit(1).Find(&current)
	if result.Error != nil || result.RowsAffected > 0 {
		return result.Error
	}
	if err := correctCSP(tx); err != nil {
		return err
	}
	next, err := cspSnapshot(false)
	if err != nil {
		return err
	}
	if err := tx.Model(&formula.FormulaSet{}).Where("class_id = ?", class.ID).Update("revision", "legacy").Error; err != nil {
		return err
	}
	return importSets(tx, class, *next)
}
