package types

type DiyRankingCompetitionResult struct {
	ID              int64  `json:"id"`
	WcaID           string `json:"wca_id" gorm:"column:person_id"`
	Name            string `json:"name"`
	CompetitionID   string `json:"competition_id"`
	CompetitionName string `json:"competition_name"`
	CompetitionDate string `json:"competition_date" gorm:"-"`
}

type DiyRankingHistoricRecord struct {
	DiyRankingCompetitionResult
	Score       int    `json:"score"`
	RoundTypeID string `json:"round_type_id"`
}

type DiyRankingRecordSummary struct {
	EventID string                     `json:"event_id"`
	Single  []DiyRankingHistoricRecord `json:"single"`
	Average []DiyRankingHistoricRecord `json:"average"`
}

type DiyRankingPodiumResult struct {
	DiyRankingCompetitionResult
	EventID string `json:"event_id"`
	Pos     int    `json:"pos"`
	Best    int    `json:"best"`
	Average int    `json:"average"`
}

type DiyRankingPodiumStanding struct {
	Rank   int    `json:"rank" gorm:"-"`
	WcaID  string `json:"wca_id" gorm:"column:person_id"`
	Name   string `json:"name"`
	Gold   int    `json:"gold"`
	Silver int    `json:"silver"`
	Bronze int    `json:"bronze"`
	Points int    `json:"points" gorm:"-"`
}

type DiyRankingPodiumQuery struct {
	Event string `form:"event"`
	Medal int    `form:"medal" binding:"omitempty,min=1,max=3"`
	Page  int    `form:"page"`
	Size  int    `form:"size"`
	WcaID string `form:"wca_id"`
}

type DiyRankingMonthlyPoint struct {
	Year  int     `json:"year"`
	Month int     `json:"month"`
	Mean  float64 `json:"mean"`
	Count int     `json:"count"`
}
