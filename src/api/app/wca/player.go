package wca

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
)

func Players(svc *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var paging struct {
			Page int `form:"page,default=1" binding:"min=1"`
			Size int `form:"size,default=10" binding:"min=1,max=100"`
		}
		_, hasPage := ctx.GetQuery("page")
		_, hasSize := ctx.GetQuery("size")
		if (hasPage || hasSize) && ctx.ShouldBindQuery(&paging) != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid page or size"})
			return
		}
		requestCtx := ctx.Request.Context()
		out, total, err := svc.Wca.SearchPlayers(requestCtx, ctx.Param("name"), paging.Page, paging.Size)
		if requestCtx.Err() != nil {
			return
		}
		if err != nil {
			_ = ctx.Error(err)
			ctx.JSON(http.StatusServiceUnavailable, gin.H{"error": "player search unavailable"})
			return
		}
		if paging.Size > 0 {
			ctx.JSON(http.StatusOK, gin.H{"data": out, "total": total})
			return
		}
		ctx.JSON(http.StatusOK, out)
	}
}

func PlayerResults(svc *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		p := ctx.Param("wcaID")

		out, _ := svc.Wca.GetPersonResult(p)

		sort.Slice(out, func(i, j int) bool {
			if out[i].CompetitionID == out[j].CompetitionID {
				return out[i].Pos < out[j].Pos
			}
			return out[i].ID < out[j].ID
		})
		ctx.JSON(http.StatusOK, out)
	}
}

func PlayerCompetitions(svc *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		p := ctx.Param("wcaID")

		out, _ := svc.Wca.GetPersonCompetition(p)
		ctx.JSON(http.StatusOK, out)
	}
}

func PlayerPersonInfo(svc *svc.Svc) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		p := ctx.Param("wcaID")

		out, err := svc.Wca.GetPersonInfo(p)
		if err != nil {
			ctx.JSON(http.StatusNotFound, gin.H{})
			return
		}
		ctx.JSON(http.StatusOK, out)
	}
}

func BaseGetPlayerWithKey(svc *svc.Svc, key string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		p := ctx.Param("wcaID")
		var out interface{}
		var err error

		switch key {
		case "GetPersonInfo":
			out, err = svc.Wca.GetPersonInfo(p)
		case "GetPersonBestRanks":
			out, err = svc.Wca.GetPersonBestRanks(p)
		}
		if err != nil {
			ctx.JSON(http.StatusNotFound, gin.H{})
			return
		}
		ctx.JSON(http.StatusOK, out)
	}
}
