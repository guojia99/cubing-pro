package formulalibrary

import (
	"gorm.io/gorm"
	"time"
)

const DefaultLimit int64 = 10 << 20

// Only overrides are persisted. A zero limit is meaningful.
type FormulaQuota struct {
	UserID     uint  `gorm:"primaryKey;autoIncrement:false"`
	LimitBytes int64 `gorm:"not null"`
}

type PrivateFormula struct {
	OwnerID   uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	ID        string    `gorm:"type:char(36);primaryKey" json:"id"`
	Revision  string    `gorm:"type:char(16);not null" json:"revision"`
	Content   string    `gorm:"type:longtext;not null" json:"-"`
	Bytes     int64     `gorm:"not null" json:"bytes"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Publication is a point-in-time copy. Never persist a private payload here.
type PublishedFormula struct {
	ID        string     `gorm:"type:char(16);primaryKey" json:"id"`
	AuthorID  uint       `gorm:"index;not null" json:"authorId"`
	Title     string     `gorm:"size:200;not null" json:"title"`
	Cube      string     `gorm:"size:64;not null" json:"cube"`
	Content   string     `gorm:"type:longtext;not null" json:"-"`
	CreatedAt time.Time  `gorm:"index" json:"publishedAt"`
	RemovedAt *time.Time `gorm:"index" json:"-"`
}

type FormulaVote struct {
	PublicationID string `gorm:"type:char(16);primaryKey"`
	UserID        uint   `gorm:"primaryKey;autoIncrement:false;index"`
}

type FormulaFavorite struct {
	UserID        uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	PublicationID string    `gorm:"type:char(16);primaryKey" json:"id"`
	Snapshot      string    `gorm:"type:longtext;not null" json:"-"`
	CreatedAt     time.Time `json:"savedAt"`
}

func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&FormulaQuota{}, &PrivateFormula{}, &PublishedFormula{}, &FormulaVote{}, &FormulaFavorite{})
}
