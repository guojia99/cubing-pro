package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/app/statics"
	"github.com/guojia99/cubing-pro/src/api/app/statistics"
	"github.com/guojia99/cubing-pro/src/api/app/wca"
	"github.com/guojia99/cubing-pro/src/api/middleware"
	"github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/svc"
)

func StaticRouters(router *gin.RouterGroup, svc *svc.Svc) {
	static := router.Group("static")
	{
		static.GET("/image/:uid", statics.Image(svc))
	}

	diyStatic := router.Group("diy_static")
	{
		diyStatic.GET("/diy_rankings/:key", statistics.DiyRankings(svc))                   // 自定义版单
		diyStatic.GET("/diy_rankings/:key/person_list", statistics.DiyRankingsPerson(svc)) // 自定义版单
		diyStatic.GET("/diy_rankings/:key/members", statistics.DiyRankingMembers(svc))
		diyStatic.GET("/diy_rankings/:key/rating_inputs", statistics.DiyRatingRoster(svc))
		diyStatic.POST("/diy_rankings/:key/rating_inputs", statistics.DiyRatingInputs(svc))
		diyStatic.POST("/diy_rankings/:key/kinch", statistics.DiyRankingsKinch(svc)) // 自定义版单kinch
		diyStatic.Any("/diy_rankings/:key/sor", statistics.DiyRankingSor(svc))       // sor 排名
		diyStatic.POST("/diy_rankings/:key/results", statistics.DiyRankingResults(svc))
		diyStatic.GET("/diy_rankings/:key/stats", statistics.DiyRankingStats(svc))
		diyStatic.GET("/diy_rankings/:key/coverage", statistics.DiyRankingCoverage(svc))
		diyStatic.GET("/diy_rankings/:key/record_summary", statistics.DiyRankingRecordSummary(svc))
		diyStatic.GET("/diy_rankings/:key/record_history", statistics.DiyRankingRecordHistory(svc))
		diyStatic.GET("/diy_rankings/:key/podium_standings", statistics.DiyRankingPodiums(svc, true))
		diyStatic.GET("/diy_rankings/:key/podiums", statistics.DiyRankingPodiums(svc, false))
		diyStatic.GET("/diy_rankings/:key/monthly_trend", statistics.DiyRankingMonthlyTrend(svc))

		diyStatic.GET("/diy_rankings", statistics.GetDiyRankingMaps(svc))

		admin := diyStatic.Group("", middleware.JWT().MiddlewareFunc(), middleware.CheckAuthMiddlewareFunc(user.AuthAdmin, user.AuthSuperAdmin))
		admin.POST("/diy_rankings", statistics.AddDiyRankingMap(svc))
		admin.GET("/diy_rankings/:key/persons", statistics.GetDiyRankingMapPersons(svc))
		admin.POST("/diy_rankings/:key", statistics.UpdateDiyRankingMapPersons(svc))
		admin.DELETE("/diy_rankings/:key", statistics.DeleteDiyRankingMap(svc))
		admin.POST("/players", statistics.LookupDiyRankingPersons(svc))
	}

	wcaTools := router.Group("wca")
	{
		wcaTools.GET("/comps/china", wca.ChinaComps(svc)) // 获取大陆地区的比赛名称
	}
}
