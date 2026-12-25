package wca

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
)

func RatingStatus(s *svc.Svc) gin.HandlerFunc {
	return func(c *gin.Context) {
		status, err := s.Wca.RatingStatus()
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, status)
			return
		}
		c.JSON(http.StatusOK, status)
	}
}

func RatingRankings(s *svc.Svc) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q wca.RatingQuery
		if c.ShouldBindQuery(&q) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rating query"})
			return
		}
		if values, ok := c.GetQueryArray("events"); ok {
			if len(values) != 1 || values[0] == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "expected a comma-separated event list"})
				return
			}
			q.Events = strings.Split(values[0], ",")
		}
		page, err := s.Wca.GetRatingRankings(c.Request.Context(), q)
		switch {
		case errors.Is(err, wca.ErrRatingQuery):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, wca.ErrRatingsUnavailable):
			status, _ := s.Wca.RatingStatus()
			c.JSON(http.StatusServiceUnavailable, status)
		case err != nil:
			_ = c.Error(err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rating ranking unavailable"})
		default:
			c.JSON(http.StatusOK, page)
		}
	}
}
