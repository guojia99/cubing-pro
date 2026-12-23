package types

type MedalCount struct {
	Gold   int `json:"gold"`
	Silver int `json:"silver"`
	Bronze int `json:"bronze"`
	Total  int `json:"total"`
}

type RecordCount struct {
	National    int `json:"national"`
	Continental int `json:"continental"`
	World       int `json:"world"`
	Total       int `json:"total"`
}

// WorldTopTimes holds PB cutoffs in centiseconds for one speed event and metric.
type WorldTopTimes struct {
	Top3    int `json:"top3"`
	Top10   int `json:"top10"`
	Top25   int `json:"top25"`
	Top50   int `json:"top50"`
	Top200  int `json:"top200"`
	Top1000 int `json:"top1000"`
}

// AsOf is the UTC date in the export name. Never use the API request date.
type RatingSnapshot struct {
	AsOf   string        `json:"as_of,omitempty"`
	Events RatingTargets `json:"events"`
}

// RatingTargets is indexed by event and metric, including events without a PB.
// ByPoints uses WCA result units. 28 denotes the top-three Ex distinction.
type RatingTargets map[string]map[string]RatingMetricTargets

type RatingMetricTargets struct {
	WorldBest     int            `json:"world_best,omitempty"`
	WorldTopTimes *WorldTopTimes `json:"world_top_times,omitempty"`
	ByPoints      map[int]int    `json:"by_points,omitempty"`
}

type PersonResult struct {
	EventId           string         `json:"eventId"`
	Best              int            `json:"best,omitempty"`
	BestStr           string         `json:"bestStr,omitempty"`
	PersonName        string         `json:"personName,omitempty"`
	PersonId          string         `json:"personId"` // wcaId
	WorldRank         int            `json:"world_rank"`
	WorldCount        int            `json:"world_count,omitempty"`
	WorldParticipants int            `json:"world_participants,omitempty"`
	WorldBest         int            `json:"world_best,omitempty"`
	WorldTopTimes     *WorldTopTimes `json:"world_top_times,omitempty"`
	ContinentRank     int            `json:"continent_rank"`
	CountryRank       int            `json:"country_rank"`

	Rank  int    `json:"rank"` // diy rank
	Times string `json:"times,omitempty"`
}

type PersonalRecord struct {
	Best *PersonResult `json:"single"`
	Avg  *PersonResult `json:"average"`
}

type PersonInfo struct {
	RatingTargets    *RatingSnapshot           `json:"rating_targets,omitempty"`
	PersonName       string                    `json:"name"`
	WcaID            string                    `json:"wcaId"`
	CountryID        string                    `json:"countryId"`
	Gender           string                    `json:"gender"`
	CountryIso2      string                    `json:"country_iso2"`
	PersonalRecords  map[string]PersonalRecord `json:"personal_records"`
	CompetitionCount int                       `json:"competition_count"`
	MedalCount       MedalCount                `json:"medalCount"`
	RecordCount      RecordCount               `json:"recordCount"`

	Geos []PersonInfoGeo `json:"geos"`
}

type PersonInfoGeo struct {
	CountryIso2 string `json:"iso2"`
	CountryID   string `json:"countryId"`
	Province    string `json:"province,omitempty"` // 省份 仅中国
	City        string `json:"city"`               // 城市
	Count       int    `json:"count"`
}

type (
	PersonBestRank struct {
		Best map[string]PersonResult `json:"best"`
		Avg  map[string]PersonResult `json:"average"`
	}

	PersonBestRanks struct {
		//All    PersonBestRank `json:"all"`
		WithNR PersonBestRank `json:"withNR"`
		WithCR PersonBestRank `json:"withCR"`
		WithWR PersonBestRank `json:"withWR"`
	}
)

type RankEntry struct {
	PersonID string `json:"personId"`
	EventID  string `json:"eventId"`
	Rank     int    `json:"rank"`
	// Missing 为 true 表示该选手在本项目中无有效排名，Rank 为计入 Sor 时使用的 defaultRank
	Missing bool `json:"missing,omitempty"`
}

type RankWithEventsStatic struct {
	WcaID string `json:"wcaId"`
	Name  string `json:"name"`
	Rank  int    `json:"rank"`
	Count int    `json:"count"` // 排名总和

	Country    string      `json:"country"`     // 国家地区
	RankEntrys []RankEntry `json:"rankEntries"` // 详细排行信息
}

type RankWithEventsGrouptatic struct {
	WcaID  string   `json:"wcaId"`
	Name   string   `json:"name"`
	Events []string `json:"events"`

	Rank  int `json:"rank"`
	Count int `json:"count"`
}
