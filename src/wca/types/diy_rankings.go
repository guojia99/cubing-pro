package types

const DefaultDiyRankingPageSize = 100

type DiyRankingRecord struct {
	Single  int
	Average int
}

type DiyRankingPerson struct {
	Person
	Records map[string]DiyRankingRecord
}

type DiyRankingQuery struct {
	Event   string `json:"event" binding:"required"`
	Average bool   `json:"average"`
	Scope   string `json:"scope" binding:"omitempty,oneof=all best first_competition"`
	Page    int    `json:"page"`
	Size    int    `json:"size"`
	WcaID   string `json:"wca_id"`
}

type DiyRankingResult struct {
	ID              int64  `json:"id,omitempty"`
	Rank            int    `json:"rank"`
	WcaID           string `json:"wca_id" gorm:"column:person_id"`
	Name            string `json:"name"`
	Score           int    `json:"score"`
	CompetitionID   string `json:"competition_id,omitempty"`
	CompetitionName string `json:"competition_name,omitempty"`
	CompetitionDate string `json:"competition_date,omitempty" gorm:"-"`
	RoundTypeID     string `json:"round_type_id,omitempty"`
}
