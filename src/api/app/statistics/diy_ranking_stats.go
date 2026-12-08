package statistics

import (
	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	_interface "github.com/guojia99/cubing-pro/src/internel/convenient/interface"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
)

func DiyRankingStats(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		event := ctx.Query("event")
		if len(wca.DiyRankingEvents([]string{event})) == 0 {
			exception.ErrInvalidInput.ResponseWithError(ctx, "无效的 WCA 项目")
			return
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		people, err := service.Wca.GetDiyRankingRecords(ctx.Request.Context(), ids, []string{event})
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		exception.ResponseOK(ctx, _interface.DiyRankingStatistics(people, event))
	}
}

func DiyRankingCoverage(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req diyRankingPageReq
		if err := ctx.ShouldBindQuery(&req); err != nil {
			exception.ErrRequestBinding.ResponseWithError(ctx, err)
			return
		}
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		events := wca.DiyRankingEvents(nil)
		people, err := service.Wca.GetDiyRankingRecords(ctx.Request.Context(), ids, events)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		respondDiyRankingPage(ctx, _interface.DiyRankingCoverage(people, events), req, func(row _interface.DiyRankingCoverageRow) string { return row.WcaID })
	}
}
