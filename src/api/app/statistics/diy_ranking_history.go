package statistics

import (
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	app_utils "github.com/guojia99/cubing-pro/src/api/utils"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
)

type diyRankingHistoryReq struct {
	diyRankingPageReq
	Event   string `form:"event" binding:"required"`
	Average bool   `form:"average"`
}

func readDiyRankingHistoryReq(ctx *gin.Context) (diyRankingHistoryReq, bool) {
	var req diyRankingHistoryReq
	if err := ctx.ShouldBindQuery(&req); err != nil {
		exception.ErrRequestBinding.ResponseWithError(ctx, err)
		return req, false
	}
	if len(wca.DiyRankingEvents([]string{req.Event})) == 0 {
		exception.ErrInvalidInput.ResponseWithError(ctx, "无效的 WCA 项目")
		return req, false
	}
	return req, true
}

func DiyRankingRecordSummary(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		rows, err := service.Wca.GetDiyRankingRecordSummary(ctx.Request.Context(), ids)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, rows)
	}
}

func DiyRankingRecordHistory(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req, ok := readDiyRankingHistoryReq(ctx)
		if !ok {
			return
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		rows, err := service.Wca.GetDiyRankingRecordHistory(ctx.Request.Context(), ids, req.Event, req.Average)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		respondDiyRankingPage(ctx, rows, req.diyRankingPageReq, func(row types.DiyRankingHistoricRecord) string { return row.WcaID })
	}
}

func DiyRankingMonthlyTrend(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req, ok := readDiyRankingHistoryReq(ctx)
		if !ok {
			return
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		points, err := service.Wca.GetDiyRankingMonthlyTrend(ctx.Request.Context(), ids, req.Event, req.Average)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, points)
	}
}

func DiyRankingPodiums(service *svc.Svc, standings bool) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req types.DiyRankingPodiumQuery
		if err := ctx.ShouldBindQuery(&req); err != nil {
			exception.ErrRequestBinding.ResponseWithError(ctx, err)
			return
		}
		if req.Event != "" && len(wca.DiyRankingEvents([]string{req.Event})) == 0 &&
			!slices.Contains([]string{"333ft", "magic", "mmagic", "333mbo"}, req.Event) {
			exception.ErrInvalidInput.ResponseWithError(ctx, "无效的 WCA 项目")
			return
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		if standings {
			rows, err := service.Wca.GetDiyRankingPodiumStandings(ctx.Request.Context(), ids, req)
			if err != nil {
				respondDiyRankingDBError(ctx, err)
				return
			}
			page := diyRankingPageReq{Page: req.Page, Size: req.Size, WcaID: req.WcaID}
			respondDiyRankingPage(ctx, rows, page, func(row types.DiyRankingPodiumStanding) string { return row.WcaID })
			return
		}
		rows, total, err := service.Wca.GetDiyRankingPodiumResults(ctx.Request.Context(), ids, req)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, app_utils.GenerallyListResp{Items: rows, Total: total})
	}
}
