package wca

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/guojia99/cubing-pro/src/wca/rating"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

type RatingStatus struct {
	Status          string   `json:"status"`
	AsOf            string   `json:"as_of"`
	PendingAsOf     string   `json:"pending_as_of,omitempty"`
	ScoreVersion    string   `json:"score_version"`
	RowCount        int      `json:"row_count"`
	BuiltAt         string   `json:"built_at,omitempty"`
	AvailableEvents []string `json:"available_events"`
}

type ratingPair struct {
	WCA     string `json:"wca_db"`
	Ratings string `json:"rating_db"`
}

type ratingManifest struct {
	RatingStatus
	ratingPair
	Previous ratingPair `json:"previous"`
}

const ratingFile = "ratings.json"

var ratingSchema = regexp.MustCompile(`^wca_rating_[0-9]{8}_[a-z0-9]+_[0-9]+$`)

func readRatings(path string) (ratingManifest, error) {
	var m ratingManifest
	data, err := os.ReadFile(filepath.Join(path, ratingFile))
	if os.IsNotExist(err) {
		m.Status = "pending"
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.Status != "ready" && m.Status != "building" && m.Status != "failed" {
		return m, errors.New("invalid WCA rating status")
	}
	if m.Ratings != "" || m.WCA != "" || m.Status == "ready" {
		day, err := time.Parse("wca_20060102", m.WCA)
		if err != nil || day.Format(time.DateOnly) != m.AsOf || !ratingSchema.MatchString(m.Ratings) ||
			!strings.HasPrefix(m.Ratings, "wca_rating_"+day.Format("20060102")+"_") || m.ScoreVersion == "" ||
			m.RowCount < 1 || len(m.AvailableEvents) < 3 {
			return m, errors.New("invalid WCA rating manifest")
		}
	}
	return m, nil
}

func (m ratingManifest) publish(path string) error {
	f, err := os.CreateTemp(path, ".ratings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(m); err == nil {
		err = f.Chmod(0644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(path, ratingFile))
}

func (m ratingManifest) protects(db string) bool {
	return db == m.WCA || db == m.Ratings || db == m.Previous.WCA || db == m.Previous.Ratings
}

// MySQL locks belong to a connection. Keep it pinned through publication and
// release it even on request cancellation; separate processes share the lock.
var errRatingBusy = errors.New("rating job already running")

func withRatingLock(db *gorm.DB, name string, wait int, fn func(*gorm.DB) error) error {
	return db.Connection(func(conn *gorm.DB) error {
		conn = conn.Session(&gorm.Session{NewDB: true})
		var ok sql.NullInt64
		if err := conn.Raw("SELECT GET_LOCK(?, ?)", name, wait).Scan(&ok).Error; err != nil {
			return err
		}
		if !ok.Valid || ok.Int64 != 1 {
			return errRatingBusy
		}
		defer func() {
			if err := conn.WithContext(context.Background()).Exec("DO RELEASE_LOCK(?)", name).Error; err != nil {
				log.Printf("rating lock release: %v", err)
			}
		}()
		return fn(conn)
	})
}

func (s *syncer) syncRatings() error {
	err := withRatingLock(s.db, "wca_rating_sync", 0, func(conn *gorm.DB) error {
		m, err := readRatings(s.DbPath)
		if err != nil {
			return err
		}
		day, err := time.Parse("wca_20060102", s.currentDB)
		if err != nil {
			return err
		}
		// A slower process must not publish a stale export over a newer one.
		if m.WCA > s.currentDB {
			return nil
		}
		if m.WCA == s.currentDB && m.ScoreVersion == rating.Version && m.Status == "ready" {
			// A restored manifest can outlive its database. Rebuild missing tables.
			var tables int
			if err := conn.Raw(`SELECT COUNT(*) FROM information_schema.tables
 WHERE table_schema=? AND table_name IN ('scores','details','rank_cache','rank_overview','rank_group_total','rank_all_events')`,
				m.Ratings).Scan(&tables).Error; err != nil {
				return err
			}
			if tables == 6 {
				return s.clean()
			}
		}
		err = s.rebuildRatings(conn, m, day)
		// Failed builds leave the last successful pair pinned while raw exports rotate.
		return errors.Join(err, s.clean())
	})
	if errors.Is(err, errRatingBusy) {
		return nil
	}
	return err
}

func (s *syncer) rebuildRatings(conn *gorm.DB, old ratingManifest, day time.Time) (err error) {
	old.Status = "building"
	old.PendingAsOf = day.Format(time.DateOnly)
	if err = old.publish(s.DbPath); err != nil {
		return err
	}
	schema := fmt.Sprintf("wca_rating_%s_%s_%d", day.Format("20060102"), strings.ReplaceAll(rating.Version, "-", ""), time.Now().UnixNano())
	created := false
	defer func() {
		if err == nil {
			return
		}
		old.Status = "failed"
		if e := old.publish(s.DbPath); e != nil {
			log.Printf("rating failure status: %v", e)
		}
		if created {
			if e := conn.Exec("DROP DATABASE `" + schema + "`").Error; e != nil {
				log.Printf("rating cleanup: %v", e)
			}
		}
	}()
	if err = conn.Exec("CREATE DATABASE `" + schema + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci").Error; err != nil {
		return err
	}
	created = true
	target, err := gorm.Open(mysql.Open(s.DbURL+schema+mysqlOtherSet), &gorm.Config{})
	if err != nil {
		return err
	}
	defer closeRatingDB(target)
	n, events, err := buildRatingSnapshot(conn, target, day)
	if err != nil {
		return err
	}
	next := ratingManifest{
		ratingPair: ratingPair{s.currentDB, schema},
		Previous:   old.ratingPair,
		RatingStatus: RatingStatus{
			Status: "ready", AsOf: old.PendingAsOf, ScoreVersion: rating.Version,
			RowCount: n, AvailableEvents: events, BuiltAt: time.Now().UTC().Format(time.RFC3339),
		},
	}
	return next.publish(s.DbPath)
}

func closeRatingDB(db *gorm.DB) {
	if db != nil {
		if pool, err := db.DB(); err == nil {
			_ = pool.Close()
		}
	}
}

// The API and the importer may be separate processes. Read the small atomic
// pointer on demand; reuse connection pools while a generation is active.
type ratingReader struct {
	sync.Mutex
	current, previous *ratingGeneration
	lastStatus        RatingStatus
}

type ratingGeneration struct {
	ratingPair
	raw, board *gorm.DB
}

func (w *wca) readGeneration() (RatingStatus, *ratingGeneration, error) {
	r := &w.ratings
	r.Lock()
	defer r.Unlock()
	m, err := readRatings(w.dbPath)
	// Keep all rating consumers on the same usable pair if the pointer is
	// temporarily unreadable or a new database cannot be opened yet.
	fallback := func(cause error) (RatingStatus, *ratingGeneration, error) {
		if r.current == nil {
			return m.RatingStatus, nil, cause
		}
		status := r.lastStatus
		status.Status = "failed"
		if m.AsOf > status.AsOf {
			status.PendingAsOf = m.AsOf
		}
		return status, r.current, nil
	}
	if err != nil || m.Ratings == "" {
		return fallback(err)
	}
	if r.current != nil && r.current.ratingPair == m.ratingPair {
		r.lastStatus = m.RatingStatus
		return m.RatingStatus, r.current, nil
	}
	raw, err := gorm.Open(mysql.Open(w.dbURL+m.WCA+mysqlOtherSet), &gorm.Config{})
	if err != nil {
		return fallback(err)
	}
	board, err := gorm.Open(mysql.Open(w.dbURL+m.Ratings+mysqlOtherSet), &gorm.Config{})
	if err != nil {
		closeRatingDB(raw)
		return fallback(err)
	}
	if r.previous != nil {
		closeRatingDB(r.previous.raw)
		closeRatingDB(r.previous.board)
	}
	r.lastStatus = m.RatingStatus
	r.previous, r.current = r.current, &ratingGeneration{m.ratingPair, raw, board}
	return m.RatingStatus, r.current, nil
}

func (w *wca) ratingDatabase() (*gorm.DB, string) {
	_, g, _ := w.readGeneration()
	if g != nil {
		return g.raw, g.WCA
	}
	return w.rawDatabase()
}

func RatingDatabase(client WCA) *gorm.DB {
	if w, ok := client.(*wca); ok && w != nil {
		db, _ := w.ratingDatabase()
		return db
	}
	return nil
}

func (w *wca) RatingStatus() (RatingStatus, error) {
	status, g, err := w.readGeneration()
	if err == nil && g == nil {
		err = ErrRatingsUnavailable
	}
	return status, err
}
