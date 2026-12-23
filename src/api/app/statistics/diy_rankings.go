package statistics

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	app_utils "github.com/guojia99/cubing-pro/src/api/utils"
	_interface "github.com/guojia99/cubing-pro/src/internel/convenient/interface"
	"github.com/guojia99/cubing-pro/src/internel/convenient/job"
	basemodel "github.com/guojia99/cubing-pro/src/internel/database/model/base"
	"github.com/guojia99/cubing-pro/src/internel/database/model/system"
	user_model "github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	diyRankingPersonPattern = regexp.MustCompile(`^[0-9]{4}[A-Z]{4}[0-9]{2}$`)
	errDiyRankingExists     = errors.New("榜单标识已被使用")
)

func diyRankingKeys(db *gorm.DB) ([]string, error) {
	var registry system.KeyValue
	err := db.First(&registry, "id = ?", job.DiyRankingsKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	err = json.Unmarshal([]byte(registry.Value), &keys)
	return keys, err
}

func lockDiyRankingKeys(tx *gorm.DB) ([]string, error) {
	registry := system.KeyValue{
		StringIDModel: basemodel.StringIDModel{ID: job.DiyRankingsKey},
		Value:         "[]",
		Description:   "自定义WCAID榜单列表",
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&registry).Error; err != nil {
		return nil, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&registry).Error; err != nil {
		return nil, err
	}
	var keys []string
	err := json.Unmarshal([]byte(registry.Value), &keys)
	return keys, err
}

func saveDiyRankingKeys(tx *gorm.DB, keys []string) error {
	data, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	return tx.Model(&system.KeyValue{}).Where("id = ?", job.DiyRankingsKey).Update("value", string(data)).Error
}

func diyRankingRoster(db *gorm.DB, key string) ([]string, error) {
	keys, err := diyRankingKeys(db)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(keys, key) {
		return nil, gorm.ErrRecordNotFound
	}
	if key == job.DiyCubingProKey {
		return siteRankingRoster(db)
	}

	var board system.KeyValue
	if err := db.First(&board, "id = ?", key).Error; err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(board.Value), &ids); err != nil {
		return nil, err
	}
	return normalizeDiyRankingRoster(ids), nil
}

func siteRankingRoster(db *gorm.DB) ([]string, error) {
	var ids []string
	if err := db.Model(&user_model.User{}).Distinct("wca_id").Where("wca_id <> ''").Order("wca_id").Pluck("wca_id", &ids).Error; err != nil {
		return nil, err
	}
	return normalizeDiyRankingRoster(ids), nil
}

func normalizeDiyRankingRoster(ids []string) []string {
	roster := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.ToUpper(strings.TrimSpace(id))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		roster = append(roster, id)
	}
	return roster
}

func readDiyRankingRoster(ctx *gin.Context, service *svc.Svc) ([]string, bool) {
	ids, err := diyRankingRoster(service.DB.WithContext(ctx.Request.Context()), ctx.Param("key"))
	if err != nil {
		respondDiyRankingDBError(ctx, err)
		return nil, false
	}
	ctx.Header("Cache-Control", "no-store")
	return ids, true
}

func respondDiyRankingDBError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		exception.ErrResourceNotFound.ResponseWithError(ctx, "榜单不存在")
	case errors.Is(err, errDiyRankingExists):
		exception.ErrResourceConflict.ResponseWithError(ctx, err)
	default:
		exception.ErrDatabase.ResponseWithError(ctx, err)
	}
}

func GetDiyRankingMaps(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		db := service.DB.WithContext(ctx.Request.Context())
		keys, err := diyRankingKeys(db)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		out := make([]system.KeyValue, 0, len(keys))
		if len(keys) > 0 {
			if err := db.Where("id IN ?", keys).Order("created_at, id").Find(&out).Error; err != nil {
				respondDiyRankingDBError(ctx, err)
				return
			}
		}

		if i := slices.IndexFunc(out, func(board system.KeyValue) bool { return board.ID == job.DiyCubingProKey }); i >= 0 {
			ids, err := siteRankingRoster(db)
			if err != nil {
				respondDiyRankingDBError(ctx, err)
				return
			}
			data, err := json.Marshal(ids)
			if err != nil {
				respondDiyRankingDBError(ctx, err)
				return
			}
			out[i].Value = string(data)
		}
		ctx.Header("Cache-Control", "no-store")
		exception.ResponseOK(ctx, out)
	}
}

type AddDiyRankingMapReq struct {
	Key         string `json:"key"`
	Description string `json:"description" binding:"required,max=100"`
}

func protectedDiyRankingKey(key string) bool {
	return strings.EqualFold(key, job.DiyRankingsKey) || strings.EqualFold(key, job.DiyCubingProKey)
}

func AddDiyRankingMap(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req AddDiyRankingMapReq
		if err := ctx.ShouldBindJSON(&req); err != nil {
			exception.ErrRequestBinding.ResponseWithError(ctx, err)
			return
		}
		req.Key = strings.TrimSpace(req.Key)
		req.Description = strings.TrimSpace(req.Description)
		if req.Key == "" || req.Key == "." || req.Key == ".." || utf8.RuneCountInString(req.Key) > 50 ||
			strings.ContainsAny(req.Key, `/\`) || strings.ContainsFunc(req.Key, unicode.IsControl) ||
			protectedDiyRankingKey(req.Key) || req.Description == "" {
			exception.ErrInvalidInput.ResponseWithError(ctx, "无效的榜单标识或描述")
			return
		}

		err := service.DB.WithContext(ctx.Request.Context()).Transaction(func(tx *gorm.DB) error {
			keys, err := lockDiyRankingKeys(tx)
			if err != nil {
				return err
			}
			var existing system.KeyValue
			if err := tx.Unscoped().First(&existing, "id = ?", req.Key).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
				if err == nil {
					return errDiyRankingExists
				}
				return err
			}
			board := system.KeyValue{StringIDModel: basemodel.StringIDModel{ID: req.Key}, Value: "[]", Description: req.Description}
			if err := tx.Create(&board).Error; err != nil {
				return err
			}
			if !slices.Contains(keys, req.Key) {
				keys = append(keys, req.Key)
			}
			return saveDiyRankingKeys(tx, keys)
		})
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, nil)
	}
}

type UpdateDiyRankingMapPersonsReq struct {
	Persons     []string `json:"persons" binding:"required"`
	Description string   `json:"description" binding:"max=100"`
}

func bindDiyRankingPersons(ctx *gin.Context, req *UpdateDiyRankingMapPersonsReq) ([]string, bool) {
	if err := ctx.ShouldBindJSON(req); err != nil {
		exception.ErrRequestBinding.ResponseWithError(ctx, err)
		return nil, false
	}
	ids := normalizeDiyRankingRoster(req.Persons)
	for _, id := range ids {
		if !diyRankingPersonPattern.MatchString(id) {
			exception.ErrInvalidInput.ResponseWithError(ctx, fmt.Sprintf("无效的 WCA ID %s", id))
			return nil, false
		}
	}
	return ids, true
}

func UpdateDiyRankingMapPersons(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		key := ctx.Param("key")
		if protectedDiyRankingKey(key) {
			exception.ErrForbidden.ResponseWithError(ctx, nil)
			return
		}
		var req UpdateDiyRankingMapPersonsReq
		ids, ok := bindDiyRankingPersons(ctx, &req)
		if !ok {
			return
		}
		err := service.DB.WithContext(ctx.Request.Context()).Transaction(func(tx *gorm.DB) error {
			keys, err := lockDiyRankingKeys(tx)
			if err != nil {
				return err
			}
			if !slices.Contains(keys, key) {
				return gorm.ErrRecordNotFound
			}
			data, err := json.Marshal(ids)
			if err != nil {
				return err
			}
			updates := map[string]any{"value": string(data)}
			if description := strings.TrimSpace(req.Description); description != "" {
				updates["description"] = description
			}
			updated := tx.Model(&system.KeyValue{}).Where("id = ?", key).Updates(updates)
			if updated.Error == nil && updated.RowsAffected == 0 {
				var board system.KeyValue
				return tx.First(&board, "id = ?", key).Error
			}
			return updated.Error
		})
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, nil)
	}
}

func DeleteDiyRankingMap(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		key := ctx.Param("key")
		if protectedDiyRankingKey(key) {
			exception.ErrForbidden.ResponseWithError(ctx, nil)
			return
		}

		err := service.DB.WithContext(ctx.Request.Context()).Transaction(func(tx *gorm.DB) error {
			keys, err := lockDiyRankingKeys(tx)
			if err != nil {
				return err
			}
			if !slices.Contains(keys, key) {
				return gorm.ErrRecordNotFound
			}
			keys = slices.DeleteFunc(keys, func(id string) bool { return id == key })
			if err := saveDiyRankingKeys(tx, keys); err != nil {
				return err
			}
			return tx.Unscoped().Where("id IN ?", []string{key, path.Join(job.DiyRankingsKey, key, "data")}).
				Delete(&system.KeyValue{}).Error
		})
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, nil)
	}
}

func LookupDiyRankingPersons(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req UpdateDiyRankingMapPersonsReq
		ids, ok := bindDiyRankingPersons(ctx, &req)
		if !ok {
			return
		}
		members, err := service.Wca.GetDiyRankingMembers(ctx.Request.Context(), ids)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, members)
	}
}

func GetDiyRankingMapPersons(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ids, ok := readDiyRankingRoster(ctx, service)
		if ok {
			exception.ResponseOK(ctx, ids)
		}
	}
}

func DiyRankingsPerson(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		out := make([]types.PersonInfo, 0, len(ids))
		for _, id := range ids {
			profile, err := service.Wca.GetPersonInfo(id)
			if err == nil {
				profile.PersonalRecords = nil
				profile.RatingTargets = nil
				out = append(out, profile)
			}
		}
		exception.ResponseOK(ctx, out)
	}
}

func DiyRankingMembers(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		members, err := service.Wca.GetDiyRankingMembers(ctx.Request.Context(), ids)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, members)
	}
}

func DiyRatingInputs(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req struct {
			Persons []string `json:"persons" binding:"required,min=1,max=25"`
		}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			exception.ErrRequestBinding.ResponseWithError(ctx, err)
			return
		}
		ids := normalizeDiyRankingRoster(req.Persons)
		if len(ids) == 0 {
			exception.ErrInvalidInput.ResponseWithError(ctx, "请提供选手 WCA ID")
			return
		}
		roster, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		for _, id := range ids {
			if !slices.Contains(roster, id) {
				exception.ErrInvalidInput.ResponseWithError(ctx, "选手不在当前榜单")
				return
			}
		}
		data, err := service.Wca.GetDiyRatingInputs(ctx.Request.Context(), ids)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, data)
	}
}

func DiyRankings(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		events := wca.DiyRankingEvents(nil)
		// The radar reserves FTO before the other DIY rankings add it to their event list.
		if !slices.Contains(events, "fto") {
			events = append(events, "fto")
		}
		people, err := service.Wca.GetDiyRankingRecords(ctx.Request.Context(), ids, events)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		// Keep the original event map response for older clients.
		out := make(map[string][]job.WcaResult, len(events))
		for _, event := range events {
			single := _interface.DiyRankingEventScores(people, event, false)
			average := _interface.DiyRankingEventScores(people, event, true)
			if event == "fto" && len(single) == 0 && len(average) == 0 {
				continue
			}
			rows := make([]job.WcaResult, max(len(single), len(average)))
			for i, item := range single {
				rows[i].BestRank, rows[i].BestPersonName, rows[i].BestPersonWCAID = item.Rank, item.Name, item.WcaID
				rows[i].BestStr = _interface.FormatDiyRankingScore(item.Score, event, false)
			}
			for i, item := range average {
				rows[i].AvgRank, rows[i].AvgPersonName, rows[i].AvgPersonWCAID = item.Rank, item.Name, item.WcaID
				rows[i].AvgStr = _interface.FormatDiyRankingScore(item.Score, event, true)
			}
			out[event] = rows
		}
		exception.ResponseOK(ctx, out)
	}
}

func DiyRankingResults(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req types.DiyRankingQuery
		if err := ctx.ShouldBindJSON(&req); err != nil {
			exception.ErrRequestBinding.ResponseWithError(ctx, err)
			return
		}
		if len(wca.DiyRankingEvents([]string{req.Event})) == 0 {
			exception.ErrInvalidInput.ResponseWithError(ctx, "无效的 WCA 项目")
			return
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		items, total, err := service.Wca.GetDiyRankingResults(ctx.Request.Context(), ids, req)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, app_utils.GenerallyListResp{Items: items, Total: total})
	}
}

type diyRankingPageReq struct {
	Page  int    `form:"page" json:"page"`
	Size  int    `form:"size" json:"size"`
	WcaID string `form:"wca_id" json:"wca_id"`
}

type diyRankingEventsReq struct {
	diyRankingPageReq
	Events []string `form:"events" json:"events"`
}

type diyRankingSorReq struct {
	diyRankingEventsReq
	WithSingle bool `form:"withSingle" json:"withSingle"`
	WithAvg    bool `form:"withAvg" json:"withAvg"`
}

func DiyRankingSor(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req diyRankingSorReq
		if err := ctx.ShouldBindQuery(&req); err != nil {
			exception.ErrRequestBinding.ResponseWithError(ctx, err)
			return
		}
		if ctx.Request.ContentLength != 0 {
			if err := ctx.ShouldBind(&req); err != nil {
				exception.ErrRequestBinding.ResponseWithError(ctx, err)
				return
			}
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		opt := _interface.SelectSorWithWcaIDsOption{
			Events:     wca.DiyRankingEvents(req.Events),
			WithSingle: req.WithSingle,
			WithAvg:    req.WithAvg || !req.WithSingle,
		}
		people, err := service.Wca.GetDiyRankingRecords(ctx.Request.Context(), ids, opt.Events)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		respondDiyRankingPage(ctx, _interface.DiyRankingSor(people, opt), req.diyRankingPageReq, func(row _interface.SorResult) string { return row.WcaID })
	}
}

func respondDiyRankingPage[T any](ctx *gin.Context, rows []T, req diyRankingPageReq, getID func(T) string) {
	if id := strings.ToUpper(strings.TrimSpace(req.WcaID)); id != "" {
		rows = slices.DeleteFunc(slices.Clone(rows), func(row T) bool { return getID(row) != id })
	}
	size := req.Size
	if size <= 0 {
		size = types.DefaultDiyRankingPageSize
	}
	size = min(size, 1000)
	page := max(1, req.Page)
	total := len(rows)
	items := []T{}
	if total > 0 && page-1 <= (total-1)/size {
		start := (page - 1) * size
		items = rows[start:min(start+size, total)]
	}
	exception.ResponseOK(ctx, app_utils.GenerallyListResp{Items: items, Total: int64(total)})
}
