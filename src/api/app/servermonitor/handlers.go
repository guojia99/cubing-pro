package servermonitor

import (
	"context"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	monitor "github.com/guojia99/cubing-pro/src/internel/servermonitor"
)

var historyWindows = map[string]time.Duration{
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
	"14d": monitor.Retention,
}

func Current(server *monitor.Monitor) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		exception.ResponseOK(c, server.Current(c.Request.Context()))
	}
}

func History(server *monitor.Monitor) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		window, ok := historyWindows[c.DefaultQuery("range", "24h")]
		if !ok {
			exception.ErrInvalidInput.ResponseWithError(c, "range must be one of 1h, 6h, 24h, 7d, 14d")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		history, err := server.History(ctx, time.Now(), window)
		if err != nil {
			if c.Request.Context().Err() == nil {
				log.Printf("[server monitor] read history: %v", err)
			}
			exception.ErrDatabase.ResponseWithError(c, nil)
			return
		}
		exception.ResponseOK(c, history)
	}
}
