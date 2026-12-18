package formulaforum

import "time"

type FormulaDiscussion struct {
	ID            uint    `gorm:"primaryKey"`
	SetID         *string `gorm:"type:varchar(32);uniqueIndex;check:chk_formula_discussion_public_scope,(publication_id IS NOT NULL) + (set_id IS NOT NULL) + (group_id IS NOT NULL) + (solution_id IS NOT NULL) = 1"`
	GroupID       *string `gorm:"type:varchar(32);uniqueIndex"`
	PublicationID *string `gorm:"type:char(16);uniqueIndex"`
	SolutionID    *string `gorm:"type:varchar(32);uniqueIndex"`
}

type FormulaComment struct {
	ID           uint       `gorm:"primaryKey"`
	DiscussionID uint       `gorm:"not null;index:idx_formula_thread"`
	AuthorID     uint       `gorm:"not null;index:idx_formula_author_activity,priority:1"`
	ParentID     *uint      `gorm:"index"`
	Body         string     `gorm:"size:400;not null"`
	CreatedAt    time.Time  `gorm:"index:idx_formula_author_activity,priority:3"`
	DeletedAt    *time.Time `gorm:"index:idx_formula_author_activity,priority:2"`
}

type FormulaReplyNotification struct {
	ID          uint `gorm:"primaryKey"`
	RecipientID uint `gorm:"not null;index"`
	CommentID   uint `gorm:"not null;uniqueIndex"`
	ReadAt      *time.Time
}
