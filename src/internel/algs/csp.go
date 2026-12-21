package algs

import (
	"maps"
	"slices"

	"github.com/guojia99/cubing-pro/src/internel/database/model/formula"
	"gorm.io/gorm"
)

const parallel321Even = "1191d4995aa97de5"

// Keep the source snapshot intact: the original group and moves determine the
// public case and solution IDs. These moves start in the catalog diagram's grip.
var cspCorrections = map[string]string{
	"08356d00b7ce4c69": "3,0 / -2,-4 / -2,0 / -1,-2 / -3,0 /",         // Left 5-1 / Perpendicular Edges (Even)
	"3a572c6ed0b55b06": "5,0 / 2,-1 / 2,0 / 2,1 / 3,3 /",              // 3-3 / Parallel Edges (Even)
	parallel321Even:    "-1,0 / 4,-1 / 2,0 / -1,4 / -3,0 /",           // 3-2-1 / Parallel Edges (Even)
	"ce23e8c2f6c74b79": "2,6 / 2,0 / -2,0 / 2,-3 / -1,0 / -3,0 /",     // Right Fist / Right Fist (Even)
	"b687eae8d319e2fa": "3,-2 / 0,-4 / 0,-2 / 4,-1 / -3,0 / -1,1",     // 3-1-2 / Paired Edges (Odd)
	"7c96d9e8eca1ba2c": "-4,4 / 2,-2 / -3,-2 / -2,3 / -1,-2 / -3,0 /", // 5-3 / Star (Odd)
	"2791ac9f5e577690": "-4,2 / 2,-2 / -3,-2 / -2,3 / -1,-2 / -3,0 /", // 5-3 / Star (Even)
}

func correctCSP(tx *gorm.DB) error {
	var solutions []formula.FormulaSolution
	if err := tx.Where("id IN ?", slices.Collect(maps.Keys(cspCorrections))).Order("id").Find(&solutions).Error; err != nil {
		return err
	}
	for _, s := range solutions {
		// Only the unedited import still hashes to its original ID. Preserve
		// subsequent catalog edits, including a concurrent editor's changes.
		if catalogID(s.CaseID, s.Moves) != s.ID {
			continue
		}
		result := tx.Model(&s).Where("moves = ?", s.Moves).Update("moves", cspCorrections[s.ID])
		if result.Error != nil {
			return result.Error
		}
		if s.ID == parallel321Even && result.RowsAffected == 1 {
			// Append to 5 Slices without reordering the other cases.
			const four, five = "0df59dc493621cb8", "18bda512100c0d28"
			var next int
			if err := tx.Model(&formula.FormulaCase{}).Where("group_id = ?", five).
				Select("COALESCE(MAX(position), -1) + 1").Scan(&next).Error; err != nil {
				return err
			}
			if err := tx.Model(&formula.FormulaCase{}).Where("id = ? AND group_id = ?", s.CaseID, four).
				Updates(map[string]any{"group_id": five, "position": next}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
