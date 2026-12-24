package wca_model

// Keep editions in the application database across daily WCA database swaps.
type PlayerSummary struct {
	WcaID   string `gorm:"column:wca_id;size:10;primaryKey"`
	Year    int    `gorm:"primaryKey;autoIncrement:false"`
	Version int
	Source  string `gorm:"size:32;not null"`
	Payload []byte `gorm:"type:longblob;not null"`
}

func (PlayerSummary) TableName() string { return "wca_player_summaries" }
