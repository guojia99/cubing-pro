package api

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/public"
	"github.com/guojia99/cubing-pro/src/internel/servermonitor"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"gorm.io/gorm"

	"github.com/guojia99/cubing-pro/src/api/middleware"
	"github.com/guojia99/cubing-pro/src/api/routes"
)

type API struct {
	Svc *svc.Svc

	engine *gin.Engine
}

func NewAPI(svc *svc.Svc) (*API, error) {
	if err := public.InitAlgorithms(svc); err != nil {
		return nil, fmt.Errorf("initialize formula catalog: %w", err)
	}
	monitor, err := servermonitor.New(svc.DB, func() *gorm.DB { return wca.CurrentDatabase(svc.Wca) })
	if err != nil {
		return nil, err
	}
	svc.ServerMonitor = monitor

	if svc.Cfg.APIConfig.StaticPath != "" {
		_ = os.MkdirAll(svc.Cfg.APIConfig.StaticPath, os.ModePerm)
	}
	//if svc.Cfg.APIConfig.AssetsPath != "" {
	//	_ = os.MkdirAll(svc.Cfg.APIConfig.AssetsPath, os.ModePerm)
	//}

	a := &API{
		Svc:    svc,
		engine: gin.New(),
	}

	a.engine.Use(
		gin.Logger(),
		gin.Recovery(),
		middleware.CorsMiddleware(),
	)
	a.engine.RedirectTrailingSlash = false
	//gin.SetMode(gin.ReleaseMode)

	// init middleware
	middleware.InitJWT(svc)
	middleware.InitCheckAuth(svc)

	// init routers
	group := a.engine.Group(
		"/v3/cube-api",
		//middleware.CheckHeaderMiddleware,

	)
	routes.AuthRouters(group, svc)
	routes.AdminRouters(group, svc)
	routes.CompWithOrgRouters(group, svc)
	routes.CompWithUserRouters(group, svc)
	routes.UserRouters(group, svc)
	routes.PostRouters(group, svc)
	routes.PublicRouters(group, svc)
	routes.StaticRouters(group, svc)
	routes.SportsRoutes(group, svc)
	routes.WcaRouters(group, svc)

	//group.Static("/assets", svc.Cfg.APIConfig.AssetsPath)
	return a, nil
}

func (a *API) Run(host string, port int) error {
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Svc.ServerMonitor.Run(ctx)
	return a.engine.RunListener(listener)
}
