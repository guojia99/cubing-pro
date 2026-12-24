package wca

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/crawler/cubing"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"gorm.io/gorm"
)

func PlayerSummary(s *svc.Svc) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := strings.ToUpper(strings.TrimSpace(c.Param("wcaID")))
		if wca.IsRestrictedPlayer(id) {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		current := time.Now().Year()
		year, err := strconv.Atoi(c.DefaultQuery("year", strconv.Itoa(current)))
		if err != nil || year < 1982 || year > current || !cubing.ValidateWcaIDFormat(id) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid year or WCA ID"})
			return
		}
		report, err := s.Wca.GetPlayerSummary(c.Request.Context(), s.DB, id, year)
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "competitor not found"})
		case err != nil:
			_ = c.Error(err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "summary unavailable"})
		default:
			c.JSON(http.StatusOK, report)
		}
	}
}
