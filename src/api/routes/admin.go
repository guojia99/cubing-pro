package routes

import (
	"github.com/guojia99/cubing-pro/src/api/app/formulalibrary"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/app/acknowledgments"
	"github.com/guojia99/cubing-pro/src/api/app/advertisements"
	events2 "github.com/guojia99/cubing-pro/src/api/app/events"
	"github.com/guojia99/cubing-pro/src/api/app/formulaforum"
	notify3 "github.com/guojia99/cubing-pro/src/api/app/notify"
	"github.com/guojia99/cubing-pro/src/api/app/organizers"
	"github.com/guojia99/cubing-pro/src/api/app/organizers/org_mid"
	"github.com/guojia99/cubing-pro/src/api/app/other_link"
	posts "github.com/guojia99/cubing-pro/src/api/app/post"
	"github.com/guojia99/cubing-pro/src/api/app/servermonitor"
	"github.com/guojia99/cubing-pro/src/api/app/siteannouncement"
	systemResults "github.com/guojia99/cubing-pro/src/api/app/systemResult"
	"github.com/guojia99/cubing-pro/src/api/app/users"
	"github.com/guojia99/cubing-pro/src/api/middleware"
	user2 "github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/svc"
)

func AdminRouters(router *gin.RouterGroup, svc *svc.Svc) {
	admin := router.Group(
		"/admin",
		middleware.JWT().MiddlewareFunc(),
		middleware.CheckAuthMiddlewareFunc(user2.AuthAdmin, user2.AuthSuperAdmin),
		middleware.RateLimitMiddleware(60, time.Second),
	)

	forum := admin.Group("/formula-forum")
	forum.GET("/comments", formulaforum.AdminComments(svc.DB))
	forum.DELETE("/comments/:id", formulaforum.Delete(svc.DB))

	superAdmin := router.Group(
		"/admin",
		middleware.JWT().MiddlewareFunc(),
		middleware.CheckAuthMiddlewareFunc(user2.AuthSuperAdmin),
		middleware.RateLimitMiddleware(60, time.Second),
	)
	if svc.ServerMonitor != nil {
		monitor := superAdmin.Group("/server-monitor")
		monitor.GET("/current", servermonitor.Current(svc.ServerMonitor))
		monitor.GET("/history", servermonitor.History(svc.ServerMonitor))
	}

	//// 角色管理
	//userRole := admin.Group("/user_role").Use(middleware.JWT().MiddlewareFunc()) // todo 权限控制
	//{
	//	userRole.GET("/")                         // 角色列表
	//	userRole.POST("/")                        // 添加角色
	//	userRole.DELETE("/")                      // 删除角色
	//	userRole.PUT("/")                         // 修改角色
	//	userRole.GET("/:roleId/users")            // 角色对应用户列表
	//	userRole.PUT("/:roleId/bind")             // 用户绑定角色
	//	userRole.PUT("/:roleId/unbind")           // 用户解绑角色
	//	userRole.GET("/:roleId/rules")            // 角色权限列表
	//	userRole.POST("/:roleId/rules")           // 新增角色权限
	//	userRole.DELETE("/:roleId/rules/:ruleId") // 删除角色权限
	//	userRole.PUT("/:roleId/rules/:ruleId")    // 修改角色权限
	//}

	// 项目管理
	event := superAdmin.Group("/events")
	{
		event.GET("/", events2.Events(svc))         // 项目列表
		event.POST("/", events2.CreateEvents(svc))  // 新增项目
		event.DELETE("/", events2.DeleteEvent(svc)) // 移除项目
	}

	// 通知管理
	notify := superAdmin.Group("/notify")
	{
		notify.GET("/", notify3.List(svc))                     // 通知列表
		notify.GET("/:notifyId", notify3.NotifyDetail(svc))    // 通知详情
		notify.POST("/", notify3.CreateNotify(svc))            // 添加通知
		notify.PUT("/:notifyId", notify3.UpdateNotify(svc))    // 修改通知
		notify.DELETE("/:notifyId", notify3.DeleteNotify(svc)) // 删除通知
	}

	// 系统配置
	systemResult := superAdmin.Group("/system_result")
	{

		systemResult.GET("/", systemResults.GetSystemResult(svc))           // 获取系统相关配置
		systemResult.PUT("/title", systemResults.SetSystemTitle(svc))       // 设置网站标题
		systemResult.PUT("/welcome", systemResults.SetSystemWelcome(svc))   // 设置欢迎词
		systemResult.PUT("/footer", systemResults.SetSystemFooter(svc))     // 设置网站脚注
		systemResult.PUT("/logo", systemResults.SetSystemLogo(svc))         // 设置网站logo
		systemResult.PUT("/key/:key", systemResults.SetSystemKeyValue(svc)) // 设置系统配置 key value

		systemResult.PUT("/acknowledgments", acknowledgments.SetAcknowledgments(svc)) // 赞助列表设置
		systemResult.GET("/acknowledgments", acknowledgments.GetAcknowledgments(svc)) // 赞助列表

		systemResult.GET("/site-announcement", siteannouncement.AdminGet(svc.DB))
		systemResult.POST("/site-announcement", siteannouncement.AdminPublish(svc.DB))
		systemResult.PUT("/site-announcement/:id", siteannouncement.AdminPublish(svc.DB))
		systemResult.DELETE("/site-announcement/:id", siteannouncement.AdminDelete(svc.DB))

		systemResult.GET("/advertisements", advertisements.Get(svc.DB, false))
		systemResult.PUT("/advertisements", advertisements.Put(svc.DB))
		systemResult.POST("/advertisements/image", advertisements.UploadImage(svc.DB, svc.Cfg.APIConfig.StaticPath, func(c *gin.Context) (uint, error) {
			user, err := middleware.GetAuthUser(c)
			return user.ID, err
		}))

		systemResult.PUT("/otherLinks", other_link.SetOtherLinks(svc)) // 外部链接设置
		systemResult.GET("/otherLinks", other_link.GetOtherLinks(svc)) // 外部链接
	}

	// 帖子管理
	post := superAdmin.Group("/post")
	{
		post.GET("/forums", posts.GetForums(svc))              // 板块列表
		post.POST("/forum", posts.CreateForum(svc))            // 添加板块
		post.DELETE("/forum/:forumId", posts.DeleteForum(svc)) // 删除板块

		post.GET("/topics", posts.GetAllTopics(svc))                   // 获取所有帖子(包括被删的 \ 禁用的)
		post.GET("/topics/:topicId", posts.GetTopic(svc, true))        // 帖子详情
		post.DELETE("/topics/:topicId", posts.DeleteTopic(svc, false)) // 删除帖子
		post.PUT("/topics/ban/:postId", posts.BanTopic(svc))           // 禁用帖子

		post.GET("/topics/:topicId/posts", posts.GetPosts(svc, true, false))        // 获取帖子评论列表
		post.DELETE("/topics/:topicId/posts/:postId", posts.DeletePost(svc, false)) // 删除帖子的评论
	}

	// 用户管理（管理员与超级管理员均可操作）
	user := admin.Group("/users")
	{
		user.GET("/:id/formula-quota", formulalibrary.AdminQuota(svc.DB))
		user.PUT("/:id/formula-quota", formulalibrary.AdminQuota(svc.DB))
		admin.DELETE("/shared-formulas/:id", formulalibrary.Remove(svc.DB, true))
		user.POST("/create_user", users.CreateUser(svc))         // 添加一个用户
		user.PUT("/update_user_name", users.UpdateUserName(svc)) // 修改用户名称
		user.PUT("/update_cube_id", users.UpdateUserCubeID(svc)) // 修改用户 CubeID
		user.POST("/", users.AdminUsers(svc))
		user.PUT("/ban", users.BanUser(svc))                              // 禁用用户
		user.PUT("/reset_password", users.RetrievePasswordWithAdmin(svc)) // 授权重置用户密码
		user.PUT("/update_wca_id", users.UpdateUserWCAID(svc))            // 更新用户WCAID
		user.PUT("/update_qq", users.UpdateUserQQ(svc))                   // 更新 QQ / QQUniID
		user.POST("/soft_delete", users.SoftDeleteUser(svc))              // 软删除用户
		user.POST("/purge", users.PurgeUser(svc))                         // 彻底删除已软删除用户
		user.POST("/merge_user", users.MergeUser(svc))                    // 合并两个用户
		user.POST("/update_auth", users.UpdateAuth(svc))                  // 修改用户权限
	}

	// 主办团队比赛
	comp := superAdmin.Group("/competition")
	{
		comp.GET("/organizers", organizers.AllOrganizers(svc))
		comp.POST("/organizers", organizers.AdminCreateOrganizer(svc))
		comp.GET("/organizers/:orgId", organizers.AdminGetOrganizer(svc))
		comp.PUT("/organizers/:orgId", organizers.AdminUpdateOrganizer(svc))
		comp.DELETE("/organizers/:orgId", organizers.AdminDeleteOrganizer(svc))

		comp.GET("/organizers/:orgId/groups", organizers.AdminListOrganizerGroups(svc))
		comp.POST("/organizers/:orgId/groups", organizers.AdminCreateCompetitionGroup(svc))
		comp.PUT("/groups/:groupId", organizers.AdminUpdateCompetitionGroup(svc))
		comp.DELETE("/groups/:groupId", organizers.AdminDeleteCompetitionGroup(svc))

		comp.POST("/organizers/:orgId/members", organizers.AdminAddOrganizerMember(svc))
		comp.DELETE("/organizers/:orgId/members", organizers.AdminRemoveOrganizerMember(svc))

		comp.POST("/:orgId", organizers.DoWithOrganizers(svc)) // 处理主办团队状态、留言等（兼容旧接口）
	}

	compWithAdmin := admin.Group("/competition")
	{
		compWithAdmin.GET("/filters", organizers.CompetitionFilters(svc))
		compWithAdmin.GET("/approvals/comps", organizers.Comps(svc))
		compWithAdmin.POST("/approvals/:compId/approval", organizers.ApprovalComp(svc))
		managed := compWithAdmin.Group("/comps/:compId", org_mid.AdminCompMiddleware(svc))
		managed.DELETE("", organizers.AdminDeleteComp(svc))
		managed.GET("", organizers.Comp(svc))
		managed.POST("", organizers.UpdateComp(svc))
		managed.POST("/update_name", organizers.UpdateCompName(svc))
		managed.POST("/apply", organizers.ApplyComp(svc))
		managed.POST("/end", organizers.EndComp(svc))
		managed.GET("/players", organizers.CompPlayers(svc))
		managed.POST("/players/approval/:reg_id", organizers.CompPlayerApproval(svc))
		managed.GET("/result", organizers.GetCompResult(svc))
		managed.POST("/result", organizers.AddCompResult(svc))
		managed.DELETE("/result/:result_id", organizers.DeleteCompResult(svc))
		managed.GET("/pre_results", organizers.GetCompPlayerPreResult(svc))
		managed.POST("/pre_results/:result_id/approval", organizers.AdminApprovalCompPlayerPreResult(svc))
		managed.PUT("/refresh_event", organizers.RefreshEvent(svc))
	}
}
