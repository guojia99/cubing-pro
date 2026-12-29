package wca

import (
	"context"
	"errors"
	"strings"

	"github.com/guojia99/cubing-pro/src/wca/types"
)

// CompetitionOption intentionally omits the venue, delegates and results.
type CompetitionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PublishedScramble struct {
	Group  string `json:"group"`
	Number int    `json:"number"`
	Extra  bool   `json:"extra"`
	Moves  string `json:"moves"`
}

type ScrambleSet struct {
	Competition string              `json:"competition"`
	Event       string              `json:"event"`
	Round       string              `json:"round"`
	Rounds      []string            `json:"rounds"`
	Scrambles   []PublishedScramble `json:"scrambles"`
}

func (w *wca) SearchCompetitions(ctx context.Context, query string) ([]CompetitionOption, error) {
	out := []CompetitionOption{}
	query = strings.TrimSpace(query)
	if query == "" {
		return out, nil
	}
	db := w.currentDB()
	if db == nil {
		return nil, errors.New("WCA database unavailable")
	}
	q := strings.ToLower(query)
	err := db.WithContext(ctx).Model(&types.Competition{}).Select("id, name").
		Where("cancelled = 0 AND (instr(lower(id), ?) > 0 OR instr(lower(name), ?) > 0 OR instr(lower(city_name), ?) > 0)", q, q, q).
		Order("year DESC, month DESC, day DESC, id").Limit(25).Scan(&out).Error
	return out, err
}

// Only read the public WCA export. Never access the organiser's live sets.
// An empty round lists available round IDs without transferring any moves.
func (w *wca) PublishedScrambles(ctx context.Context, competition, event, round string) (ScrambleSet, error) {
	out := ScrambleSet{Competition: competition, Event: event, Round: round, Rounds: []string{}, Scrambles: []PublishedScramble{}}
	db := w.currentDB()
	if db == nil {
		return out, errors.New("WCA database unavailable")
	}
	query := db.WithContext(ctx).Model(&types.Scramble{}).Where("competition_id = ? AND event_id = ? AND trim(scramble) <> ''", competition, event)
	if round == "" {
		err := query.Joins("LEFT JOIN round_types r ON r.id = scrambles.round_type_id").
			Group("scrambles.round_type_id, r.rank").Order("r.rank, scrambles.round_type_id").
			Pluck("scrambles.round_type_id", &out.Rounds).Error
		return out, err
	}
	var rows []types.Scramble
	err := query.Where("round_type_id = ?", round).Order("group_id, is_extra, scramble_num, id").Find(&rows).Error
	for _, row := range rows {
		moves := strings.Join(strings.Fields(row.Scramble), " ")
		if moves != "" {
			out.Scrambles = append(out.Scrambles, PublishedScramble{Group: row.GroupID, Number: int(row.ScrambleNum), Extra: row.IsExtra, Moves: moves})
		}
	}
	return out, err
}
