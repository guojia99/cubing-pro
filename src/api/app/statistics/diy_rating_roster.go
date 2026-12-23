package statistics

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	"github.com/guojia99/cubing-pro/src/internel/svc"
	"github.com/guojia99/cubing-pro/src/wca"
	"github.com/guojia99/cubing-pro/src/wca/types"
	"gorm.io/gorm"
)

const (
	ratingRosterTTL        = 5 * time.Minute
	ratingRosterCacheBytes = 64 << 20
)

// Each board has at most one current response. A different ordered membership
// or WCA database handle replaces it immediately, even while it is loading.
type ratingRosterEntry struct {
	db      *gorm.DB
	ids     []string
	ready   chan struct{}
	expires time.Time
	body    []byte // gzip-compressed JSON
	etag    string
	err     error
}

type ratingRosterCache struct {
	mu     sync.Mutex
	boards map[string]*ratingRosterEntry
}

func (c *ratingRosterCache) get(ctx context.Context, board string, db *gorm.DB, ids []string, load func() ([]byte, error)) (*ratingRosterEntry, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		entry := c.boards[board]
		if entry == nil || entry.db != db || !slices.Equal(entry.ids, ids) || entry.expired(time.Now()) {
			entry = &ratingRosterEntry{
				db: db, ids: ids, ready: make(chan struct{}),
				// Release waiters with an error if the loader panics before Gin recovers.
				err: errors.New("DIY rating request interrupted"),
			}
			c.boards[board] = entry
			c.mu.Unlock()
			defer c.publish(board, entry)
			body, err := load()
			if err == nil {
				err = ctx.Err()
			}
			if err == nil {
				entry.body = body
				entry.etag = fmt.Sprintf(`W/"%x"`, sha256.Sum256(body))
			}
			entry.err = err
			return entry, err
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-entry.ready:
			// A disconnected first caller must not fail other open requests.
			if (errors.Is(entry.err, context.Canceled) || errors.Is(entry.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				continue
			}
			return entry, entry.err
		}
	}
}

func (e *ratingRosterEntry) expired(now time.Time) bool {
	return !e.expires.IsZero() && !now.Before(e.expires)
}

func (c *ratingRosterCache) publish(board string, entry *ratingRosterEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer close(entry.ready)
	if c.boards[board] != entry {
		return
	}
	if entry.err != nil || cap(entry.body) > ratingRosterCacheBytes {
		delete(c.boards, board)
		return
	}
	now := time.Now()
	entry.expires = now.Add(ratingRosterTTL)
	// Only count completed responses. The board list is small, but a single
	// board can include years of attempts for hundreds of competitors.
	var size int
	for key, item := range c.boards {
		if item.expires.IsZero() {
			continue
		}
		if item.expired(now) {
			delete(c.boards, key)
			continue
		}
		size += cap(item.body)
	}
	for size > ratingRosterCacheBytes {
		oldest := board
		for key, item := range c.boards {
			if !item.expires.IsZero() && item.expires.Before(c.boards[oldest].expires) {
				oldest = key
			}
		}
		size -= cap(c.boards[oldest].body)
		delete(c.boards, oldest)
	}
}

// Encode and compress once per board version. Keep only the compressed data
// in memory, even for callers that need an uncompressed response.
func encodeRatingRoster(rows []types.DiyRatingMember) ([]byte, error) {
	var buf bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(writer).Encode(exception.OKPayload(rows)); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func DiyRatingRoster(service *svc.Svc) gin.HandlerFunc {
	cache := ratingRosterCache{boards: make(map[string]*ratingRosterEntry)}
	return func(ctx *gin.Context) {
		// Recheck registration and membership even on a hit, including the
		// dynamic Cubing Pro board, whose members come from the users table.
		ids, ok := readDiyRankingRoster(ctx, service)
		if !ok {
			return
		}
		request := ctx.Request.Context()
		entry, err := cache.get(request, ctx.Param("key"), wca.CurrentDatabase(service.Wca), ids, func() ([]byte, error) {
			rows, err := service.Wca.GetDiyRatingRoster(request, ids)
			if err != nil {
				return nil, err
			}
			return encodeRatingRoster(rows)
		})
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		ctx.Header("Cache-Control", "private, no-cache")
		ctx.Header("ETag", entry.etag)
		ctx.Writer.Header().Add("Vary", "Accept-Encoding")
		if ctx.GetHeader("If-None-Match") == entry.etag {
			ctx.Status(http.StatusNotModified)
			return
		}
		const jsonType = "application/json; charset=utf-8"
		for encoding := range strings.SplitSeq(ctx.GetHeader("Accept-Encoding"), ",") {
			if strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
				ctx.Header("Content-Encoding", "gzip")
				ctx.Data(http.StatusOK, jsonType, entry.body)
				return
			}
		}
		reader, err := gzip.NewReader(bytes.NewReader(entry.body))
		if err != nil {
			respondDiyRankingDBError(ctx, err)
			return
		}
		defer reader.Close()
		ctx.DataFromReader(http.StatusOK, -1, jsonType, reader, nil)
	}
}
