package wca

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/internel/svc"
)

var scrambleID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func SearchCompetitions(s *svc.Svc) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := strings.TrimSpace(c.Query("q"))
		if q == "" || len(q) > 256 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid competition query"})
			return
		}
		rows, err := s.Wca.SearchCompetitions(c.Request.Context(), q)
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "competitions unavailable"})
			return
		}
		c.JSON(http.StatusOK, rows)
	}
}

func PublishedScrambles(s *svc.Svc) gin.HandlerFunc {
	return func(c *gin.Context) {
		competition, event, round := c.Param("competitionID"), c.Query("event"), c.Query("round")
		if !scrambleID.MatchString(competition) || !scrambleID.MatchString(event) || (round != "" && !scrambleID.MatchString(round)) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid competition, event or round"})
			return
		}
		set, err := s.Wca.PublishedScrambles(c.Request.Context(), competition, event, round)
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "scrambles unavailable"})
			return
		}
		c.JSON(http.StatusOK, set)
	}
}
