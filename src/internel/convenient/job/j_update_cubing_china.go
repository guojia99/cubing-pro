package job

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/guojia99/cubing-pro/src/internel/database/model/system"
	"github.com/guojia99/cubing-pro/src/robot/qq_bot/Better-Bot-Go/log"
	"gorm.io/gorm"
)

const (
	cubingChinaCompsURL        = "https://api.cubing.com/competitions"
	cubingChinaCompsPageSize   = 100
	UpdateCubingCompetitionKey = "updateCubingCompetitions_job_key"
)

var cubingAliasNonAlphanumeric = regexp.MustCompile(`[^a-zA-Z0-9]`)

type CubingCompetition struct {
	ID      string `json:"id"`
	WcaID   string `json:"wcaid"`
	Name    string `json:"name"`
	EnName  string `json:"enName"`
	City    string `json:"city"`
	Address string `json:"address"`
}

type cubingChinaCompetitionPage struct {
	Data  []cubingChinaAPICompetition `json:"data"`
	Total int                         `json:"total"`
	Skip  int                         `json:"skip"`
}

type cubingChinaAPICompetition struct {
	Alias            string                   `json:"alias"`
	WCACompetitionID string                   `json:"wcaCompetitionId"`
	Name             string                   `json:"name"`
	NameZh           string                   `json:"nameZh"`
	Locations        []cubingChinaAPILocation `json:"locations"`
}

type cubingChinaAPILocation struct {
	Index        int    `json:"index"`
	ProvinceName string `json:"provinceName"`
	CityName     string `json:"cityName"`
	Venue        string `json:"venue"`
	VenueZh      string `json:"venueZh"`
}

func (c cubingChinaAPICompetition) toCompetition() CubingCompetition {
	competition := CubingCompetition{
		ID:     c.Alias,
		WcaID:  c.WCACompetitionID,
		Name:   cmp.Or(c.NameZh, c.Name),
		EnName: c.Name,
	}
	if competition.WcaID == "" {
		competition.WcaID = cubingAliasNonAlphanumeric.ReplaceAllString(c.Alias, "")
	}
	if len(c.Locations) > 0 {
		location := slices.MinFunc(c.Locations, func(a, b cubingChinaAPILocation) int {
			return cmp.Compare(a.Index, b.Index)
		})
		competition.City = location.ProvinceName + location.CityName
		competition.Address = cmp.Or(location.VenueZh, location.Venue)
	}
	return competition
}

func getCubingChinaCompetitionPage(client *http.Client, endpoint string, skip int) (cubingChinaCompetitionPage, error) {
	var page cubingChinaCompetitionPage
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return page, err
	}
	query := req.URL.Query()
	query.Set("status", "announced")
	query.Set("type", "WCA")
	query.Set("skip", strconv.Itoa(skip))
	query.Set("take", strconv.Itoa(cubingChinaCompsPageSize))
	req.URL.RawQuery = query.Encode()
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "zh-CN")

	resp, err := client.Do(req)
	if err != nil {
		return page, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return page, fmt.Errorf("HTTP %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		return page, fmt.Errorf("decode response: %w", err)
	}
	if page.Data == nil || page.Total < 0 || page.Skip != skip {
		return page, fmt.Errorf("invalid pagination response (skip=%d, total=%d)", page.Skip, page.Total)
	}
	return page, nil
}

func fetchCubingChinaCompetitions(client *http.Client, endpoint string) ([]CubingCompetition, error) {
	var competitions []CubingCompetition
	var total int
	for {
		skip := len(competitions)
		page, err := getCubingChinaCompetitionPage(client, endpoint, skip)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch cubing competitions at skip=%d: %w", skip, err)
		}
		if skip == 0 {
			total = page.Total
		}
		if page.Total != total {
			return nil, fmt.Errorf("cubing competitions total changed at skip=%d: expected %d, got %d", skip, total, page.Total)
		}
		if expected := min(cubingChinaCompsPageSize, total-skip); len(page.Data) != expected {
			return nil, fmt.Errorf("incomplete cubing competitions page at skip=%d: expected %d, got %d", skip, expected, len(page.Data))
		}
		for _, competition := range page.Data {
			competitions = append(competitions, competition.toCompetition())
		}
		if len(competitions) == total {
			return competitions, nil
		}
	}
}

type UpdateCubingChinaComps struct {
	DB *gorm.DB
}

func (u *UpdateCubingChinaComps) Name() string { return "UpdateCubingChinaComps" }
func (u *UpdateCubingChinaComps) Run() error {
	client := &http.Client{Timeout: 20 * time.Second}
	competitions, err := fetchCubingChinaCompetitions(client, cubingChinaCompsURL)
	if err != nil {
		return err
	}
	if len(competitions) == 0 {
		return nil
	}
	if err := system.SetKeyJSONValue(u.DB, UpdateCubingCompetitionKey, competitions, "粗饼比赛列表数据"); err != nil {
		return fmt.Errorf("failed to set system key: %w", err)
	}
	log.Infof("set cubing system key ok %d", len(competitions))
	return nil
}
