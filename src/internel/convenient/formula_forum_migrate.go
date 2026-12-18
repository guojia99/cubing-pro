package convenient

import (
	"fmt"

	"github.com/guojia99/cubing-pro/src/internel/database/model/formulaforum"
	"github.com/guojia99/cubing-pro/src/internel/database/model/formulalibrary"

	"gorm.io/gorm"
)

const legacyFormulaDiscussionCheck = "chk_formula_discussion_target"

func migrateFormulaForum(db *gorm.DB) error {
	tables := []any{&formulaforum.FormulaDiscussion{}, &formulaforum.FormulaComment{}, &formulaforum.FormulaReplyNotification{}}
	if err := formulalibrary.Migrate(db); err != nil {
		return err
	}
	// Add nullable columns before replacing the old CHECK atomically. Re-running
	// after an interrupted migration is safe for both previous schema versions.
	discussion := &formulaforum.FormulaDiscussion{}
	for _, legacy := range []string{legacyFormulaDiscussionCheck, "chk_formula_discussion_scope"} {
		if !db.Migrator().HasConstraint(discussion, legacy) {
			continue
		}
		for _, field := range []string{"SetID", "PublicationID"} {
			if !db.Migrator().HasColumn(discussion, field) {
				if err := db.Migrator().AddColumn(discussion, field); err != nil {
					return err
				}
			}
		}
		if err := db.Exec(`ALTER TABLE formula_discussions DROP CHECK ` + legacy + `,
    ADD CONSTRAINT chk_formula_discussion_public_scope CHECK ((publication_id IS NOT NULL) + (set_id IS NOT NULL) + (group_id IS NOT NULL) + (solution_id IS NOT NULL) = 1) ENFORCED`).Error; err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(tables...); err != nil {
		return err
	}
	var enforced int64
	err := db.Raw(`SELECT COUNT(*) FROM information_schema.table_constraints WHERE table_schema = DATABASE()
		AND table_name = 'formula_discussions' AND constraint_type = 'CHECK'
		AND constraint_name = 'chk_formula_discussion_public_scope' AND enforced = 'YES'`).Scan(&enforced).Error
	if err != nil {
		return fmt.Errorf("checking formula discussion constraint (requires MySQL 8.0.16+): %w", err)
	}
	if enforced != 1 {
		return fmt.Errorf("formula discussion scope CHECK is not enforced")
	}
	return nil
}
