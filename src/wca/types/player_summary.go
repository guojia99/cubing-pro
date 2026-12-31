package types

// PlayerSummary is one edition. Each window is calculated from the original
// results so that distinct people and cities are counted only once per window.
type PlayerSummary struct {
	WcaID     string                        `json:"wca_id"`
	Name      string                        `json:"name"`
	Year      int                           `json:"year"`
	FirstYear int                           `json:"first_year"`
	AsOf      string                        `json:"as_of"`
	Meets     map[string]SummaryCompetition `json:"meets"`
	Periods   []SummaryPeriod               `json:"periods"`
}

type SummaryPeriod struct {
	Career         bool                 `json:"career"`
	Years          int                  `json:"years"`
	StartYear      int                  `json:"start_year"`
	Competitions   int                  `json:"competitions"`
	Rounds         int                  `json:"rounds"`
	EventCount     int                  `json:"event_count"`
	CityCount      int                  `json:"city_count"`
	MultiCity      int                  `json:"multi_city"`
	Attempts       int                  `json:"attempts"`
	Solved         int                  `json:"solved"`
	DNF            int                  `json:"dnf"`
	DNS            int                  `json:"dns"`
	SuccessRate    float64              `json:"success_rate"`
	PBs            int                  `json:"pbs"`
	SinglePBs      int                  `json:"single_pbs"`
	AveragePBs     int                  `json:"average_pbs"`
	DoublePBs      int                  `json:"double_pbs"`
	PBMeets        int                  `json:"pb_meets"`
	PBStreak       int                  `json:"pb_streak"`
	PBStreakStart  string               `json:"pb_streak_start"`
	PBStreakEnd    string               `json:"pb_streak_end"`
	LongestSingle  *SummaryRecord       `json:"longest_single"`
	LongestAverage *SummaryRecord       `json:"longest_average"`
	Finals         int                  `json:"finals"`
	Podiums        int                  `json:"podiums"`
	Medals         [3]int               `json:"medals"`
	First          SummaryCompetition   `json:"first"`
	Last           SummaryCompetition   `json:"last"`
	ElapsedDays    int                  `json:"elapsed_days"`
	TimelineIDs    []string             `json:"timeline_ids"`
	Trend          []SummaryBucket      `json:"trend"`
	Peaks          []SummaryBucket      `json:"peaks"`
	TopCity        *SummaryCity         `json:"top_city"`
	TopPBEvent     *SummaryEventLead    `json:"top_pb_event"`
	Cities         []SummaryCity        `json:"cities"`
	Events         []SummaryEvent       `json:"events"`
	ActiveMonths   int                  `json:"active_months"`
	LongestStreak  int                  `json:"longest_streak"`
	StreakStart    string               `json:"streak_start"`
	StreakEnd      string               `json:"streak_end"`
	Calendar       []int                `json:"calendar"`
	NewCities      int                  `json:"new_cities"`
	Debuts         []string             `json:"debuts"`
	CleanRounds    int                  `json:"clean_rounds"`
	Gains          []SummaryGain        `json:"gains"`
	AverageGains   []SummaryGain        `json:"average_gains"`
	NearPBs        []SummaryNearPB      `json:"near_pbs"`
	Consistency    []SummaryConsistency `json:"consistency"`
	Placements     []SummaryPlacement   `json:"placements"`
	BestRanks      []SummaryRank        `json:"best_ranks"`
	TopTen         int                  `json:"top_ten"`
	MostSolved     SummaryMeet          `json:"most_solved"`
	MostPBs        SummaryMeet          `json:"most_pbs"`
	MostEvents     SummaryMeet          `json:"most_events"`
	RepeatPeers    int                  `json:"repeat_peers"`
	NewPeers       int                  `json:"new_peers"`
	ReturningPeers int                  `json:"returning_peers"`
	PeerCount      int                  `json:"peer_count"`
	Peers          []SummaryPeer        `json:"peers"`
}

type SummaryCompetition struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Date string `json:"date"`
}

type SummaryBucket struct {
	Label        string `json:"label"`
	Competitions int    `json:"competitions"`
	Solved       int    `json:"solved"`
	PBs          int    `json:"pbs"`
	SinglePBs    int    `json:"single_pbs"`
	AveragePBs   int    `json:"average_pbs"`
	Rounds       int    `json:"rounds"`
	Finals       int    `json:"finals"`
	Podiums      int    `json:"podiums"`
}

type SummaryCity struct {
	New          bool    `json:"new"`
	City         string  `json:"city"`
	Country      string  `json:"country"`
	Lat          float64 `json:"lat"`
	Lng          float64 `json:"lng"`
	Located      bool    `json:"located"`
	FirstDate    string  `json:"first_date"`
	Competitions int     `json:"competitions"`
}

type SummaryEventLead struct {
	EventID string `json:"event_id"`
	PBs     int    `json:"pbs"`
}

type SummaryMeet struct {
	SummaryCompetition
	Solved int `json:"solved"`
	PBs    int `json:"pbs"`
	Events int `json:"events"`
}

type SummaryGain struct {
	EventID   string  `json:"event_id"`
	FromFirst bool    `json:"from_first"`
	Before    int     `json:"before"`
	Best      int     `json:"best"`
	Percent   float64 `json:"percent"`
}

type SummaryNearPB struct {
	EventID string `json:"event_id"`
	Kind    string `json:"kind"`
	MeetID  string `json:"meet_id"`
	Before  int    `json:"before"`
	Best    int    `json:"best"`
	Gap     int    `json:"gap"`
}

type SummaryRecord struct {
	EventID string `json:"event_id"`
	Before  int    `json:"before"`
	Best    int    `json:"best"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Days    int    `json:"days"`
}

type SummaryConsistency struct {
	EventID  string  `json:"event_id"`
	Best     int     `json:"best"`
	Median   int     `json:"median"`
	Rounds   int     `json:"rounds"`
	NearBest int     `json:"near_best"`
	Percent  float64 `json:"percent"`
}

type SummaryPlacement struct {
	EventID string `json:"event_id"`
	MeetID  string `json:"meet_id"`
	Place   int    `json:"place"`
	Finals  int    `json:"finals"`
	Podiums int    `json:"podiums"`
}

type SummaryRank struct {
	Scope   string `json:"scope"`
	Rank    int    `json:"rank"`
	EventID string `json:"event_id"`
	Kind    string `json:"kind"`
	Best    int    `json:"best"`
	Month   string `json:"month"` // YYYY-MM of the ranking snapshot, not necessarily the PB
}

type SummaryScramble struct {
	Group string `json:"group"`
	Moves string `json:"moves"`
}

type SummaryBest struct {
	SummaryCompetition
	Round     string            `json:"round"`
	Attempt   int               `json:"attempt"`
	Scrambles []SummaryScramble `json:"scrambles"`
}

type SummaryEventPoint struct {
	MeetID string `json:"meet_id"`
	Date   string `json:"date"`
	Best   int    `json:"best"`
}

type SummaryEvent struct {
	Source          *SummaryBest        `json:"source"`
	History         []SummaryEventPoint `json:"history"`
	AverageHistory  []SummaryEventPoint `json:"average_history"`
	AverageMeetID   string              `json:"average_meet_id"`
	CleanRounds     int                 `json:"clean_rounds"`
	PreviousBest    int                 `json:"previous_best"`
	PreviousAverage int                 `json:"previous_average"`
	FirstSingle     int                 `json:"first_single"`
	FirstAverage    int                 `json:"first_average"`
	EventID         string              `json:"event_id"`
	Rounds          int                 `json:"rounds"`
	Solved          int                 `json:"solved"`
	PBs             int                 `json:"pbs"`
	SinglePBs       int                 `json:"single_pbs"`
	AveragePBs      int                 `json:"average_pbs"`
	Attempts        int                 `json:"attempts"`
	SuccessRate     float64             `json:"success_rate"`
	Best            int                 `json:"best"`
	Average         int                 `json:"average"`
}

type SummaryPeer struct {
	MeetIDs      []string `json:"meet_ids"`
	WcaID        string   `json:"wca_id"`
	Name         string   `json:"name"`
	Competitions int      `json:"competitions"`
}
