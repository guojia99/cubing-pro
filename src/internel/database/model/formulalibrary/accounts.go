package formulalibrary

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

// Purge drops the player's own data. Favorites held by other players are
// independent snapshots, so withdrawing a publication leaves them intact.
func Purge(tx *gorm.DB, id uint) error {
	for _, m := range []any{&FormulaQuota{}, &FormulaVote{}, &FormulaFavorite{}} {
		if err := tx.Where("user_id = ?", id).Delete(m).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("owner_id = ?", id).Delete(&PrivateFormula{}).Error; err != nil {
		return err
	}
	return tx.Model(&PublishedFormula{}).Where("author_id = ? AND removed_at IS NULL", id).Update("removed_at", time.Now()).Error
}

// Merge keeps the destination quota, even when the combined library exceeds it.
// Lock both owners in a consistent order before moving rows.
func Merge(tx *gorm.DB, dst, src uint) error {
	if dst == src {
		return gorm.ErrInvalidData
	}
	var owners []uint
	if err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", []uint{dst, src}).Order("id").Pluck("id", &owners).Error; err != nil {
		return err
	}
	if len(owners) != 2 {
		return gorm.ErrRecordNotFound
	}
	var duplicates []string
	if err := tx.Table("private_formulas a").Joins("JOIN private_formulas b ON b.id=a.id AND b.owner_id=?", dst).Where("a.owner_id=?", src).Pluck("a.id", &duplicates).Error; err != nil {
		return err
	}
	for _, id := range duplicates {
		if err := tx.Model(&PrivateFormula{}).Where("owner_id = ? AND id = ?", src, id).Update("id", uuid.NewString()).Error; err != nil {
			return err
		}
	}
	if err := tx.Model(&PrivateFormula{}).Where("owner_id = ?", src).Update("owner_id", dst).Error; err != nil {
		return err
	}
	if err := tx.Model(&PublishedFormula{}).Where("author_id = ?", src).Update("author_id", dst).Error; err != nil {
		return err
	}
	for _, table := range []string{"formula_favorites", "formula_votes"} {
		if err := tx.Exec("DELETE s FROM "+table+" s JOIN "+table+" d ON d.publication_id=s.publication_id AND d.user_id=? WHERE s.user_id=?", dst, src).Error; err != nil {
			return err
		}
		if err := tx.Table(table).Where("user_id = ?", src).Update("user_id", dst).Error; err != nil {
			return err
		}
	}
	return tx.Where("user_id = ?", src).Delete(&FormulaQuota{}).Error
}
