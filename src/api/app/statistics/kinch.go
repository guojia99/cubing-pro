package statistics

import (
	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	app_utils "github.com/guojia99/cubing-pro/src/api/utils"
	_interface "github.com/guojia99/cubing-pro/src/internel/convenient/interface"
	"github.com/guojia99/cubing-pro/src/internel/database/model/event"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
)

type KinChReq struct {
	Page int `form:"page" json:"page" query:"page"`
	Size int `form:"size" json:"size" query:"size"`

	Age     int      `form:"age" query:"age" json:"age"`
	Events  []string `form:"events" json:"events" query:"events"`
	Country []string `json:"country" query:"country"`
}

func KinCh(svc *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {

		var req KinChReq
		if err := app_utils.BindAll(ctx, &req); err != nil {
			return
		}

		var events []event.Event
		if len(req.Events) == 0 {
			svc.DB.Find(&events, "is_wca = ?", true)
		} else {
			svc.DB.Find(&events, "is_wca = ? and id in ?", true, req.Events)
		}

		result, total := svc.Cov.SelectKinChSor(req.Page, req.Size, events)
		exception.ResponseOK(ctx, app_utils.GenerallyListResp{
			Items: result,
			Total: int64(total),
		})
	}
}

func SeniorKinCh(svc *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req KinChReq
		if err := app_utils.BindAll(ctx, &req); err != nil {
			return
		}
		var events []event.Event
		if len(req.Events) == 0 {
			svc.DB.Find(&events, "is_wca = ?", true)
		} else {
			svc.DB.Find(&events, "is_wca = ? and id in ?", true, req.Events)
		}

		result, total := svc.Cov.SelectSeniorKinChSor(req.Page, req.Size, req.Age, req.Country, events)
		exception.ResponseOK(ctx, app_utils.GenerallyListResp{
			Items: result,
			Total: int64(total),
		})
	}
}

func DiyRankingsKinch(service *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req diyRankingEventsReq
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
		events := wca.DiyRankingEvents(req.Events)
		people, err := service.Wca.GetDiyRankingRecords(ctx.Request.Context(), ids, events)
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		respondDiyRankingPage(ctx, _interface.DiyRankingKinch(people, events), req.diyRankingPageReq, func(row _interface.KinChSorResult) string { return row.WcaID })
	}
}
