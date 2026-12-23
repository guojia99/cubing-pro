package types

// The order of these rows is the board's tie-break order. Unknown WCA IDs
// still have a member row, with a null input for the empty radar card.
type DiyRatingMember struct {
	// One copy per roster, on the first row, shared by all world comparisons.
	RatingTargets *RatingSnapshot `json:"rating_targets,omitempty"`
	Member        Person          `json:"member"`
	Input         *DiyRatingInput `json:"input"`
}

// The roster uses the same scoring code as a player profile. Return only its
// inputs so ranking a board does not require three profile requests per member.
type DiyRatingInput struct {
	Records          map[string]map[string]DiyRatingPB `json:"personal_records"`
	Results          []DiyRatingResult                 `json:"results"`
	Competitions     []DiyRatingCompetition            `json:"competitions"`
	CompetitionCount int                               `json:"competition_count"`
}

type DiyRatingPB struct {
	Best              int            `json:"best"`
	WorldRank         int            `json:"world_rank"`
	WorldCount        int            `json:"world_count,omitempty"`
	WorldParticipants int            `json:"world_participants,omitempty"`
	WorldBest         int            `json:"world_best,omitempty"`
	WorldTopTimes     *WorldTopTimes `json:"world_top_times,omitempty"`
	CountryRank       int            `json:"country_rank,omitempty"`
}

type DiyRatingResult struct {
	PersonID              string  `json:"-"`
	ID                    int64   `json:"id"`
	CompetitionID         string  `json:"competition_id"`
	EventID               string  `json:"event_id"`
	RoundTypeID           string  `json:"round_type_id"`
	Pos                   int16   `json:"pos"`
	Best                  int     `json:"best"`
	Average               int     `json:"average"`
	RegionalSingleRecord  string  `json:"regional_single_record,omitempty"`
	RegionalAverageRecord string  `json:"regional_average_record,omitempty"`
	Attempts              []int64 `json:"attempts" gorm:"-"`
}

type DiyRatingCompetition struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	StartDate         string   `json:"start_date"`
	ChampionshipTypes []string `json:"championship_types"`
}
