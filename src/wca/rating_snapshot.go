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
	"slices"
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

type ratingManifest struct {
	RatingStatus
	WCA      string `json:"wca_db"`
	Previous string `json:"previous_wca_db,omitempty"`
}

const ratingFile = "ratings.json"

func readRatings(path string) (ratingManifest, error) {
	data, err := os.ReadFile(filepath.Join(path, ratingFile))
	if os.IsNotExist(err) {
		return ratingManifest{RatingStatus: RatingStatus{Status: "pending"}}, nil
	}
	if err != nil {
		return ratingManifest{}, err
	}
	var file struct {
		ratingManifest
		LegacyDB string `json:"rating_db"`
	}
	if err = json.Unmarshal(data, &file); err != nil {
		return ratingManifest{}, err
	}
	// A pre-migration pointer names a separate database. The next static sync
	// builds the tables in the WCA export without touching that database.
	if file.LegacyDB != "" {
		return ratingManifest{RatingStatus: RatingStatus{Status: "pending"}}, nil
	}
	m := file.ratingManifest
	if m.Status != "ready" && m.Status != "building" && m.Status != "failed" {
		return m, errors.New("invalid WCA rating status")
	}
	if m.WCA != "" || m.Status == "ready" {
		day, err := time.Parse("wca_20060102", m.WCA)
		if err != nil || day.Format(time.DateOnly) != m.AsOf || m.ScoreVersion == "" ||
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
	return db == m.WCA || db == m.Previous
}

// MySQL locks belong to a connection. Keep it pinned through publication and
// release it even on request cancellation; separate processes share the lock.
var errRatingBusy = errors.New("rating job already running")

func withRatingLock(db *gorm.DB, name string, wait int, fn func(*gorm.DB) error) error {
	return db.Connection(func(conn *gorm.DB) error {
		return ratingLockOnConn(conn.Session(&gorm.Session{NewDB: true}), name, wait, fn)
	})
}

func ratingLockOnConn(conn *gorm.DB, name string, wait int, fn func(*gorm.DB) error) error {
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
}

const ratingSyncKey = "setStaticRatingRankings"

var staticRatingTables = []string{
	"static_rating_scores", "static_rating_details",
	"static_rating_rank_overview", "static_rating_rank_group_total", "static_rating_rank_all_events",
}

func existingRatingTables(db *gorm.DB) ([]string, error) {
	var tables []string
	err := db.Raw(`SELECT table_name FROM information_schema.tables
 WHERE table_schema=DATABASE() AND table_name IN ?`, staticRatingTables).Scan(&tables).Error
	return tables, err
}

// A restored database can have a completion key but lack one of the tables.
func (s *syncer) ratingSyncComplete() bool {
	m, err := readRatings(s.DbPath)
	if err != nil || m.Status != "ready" || m.WCA != s.currentDB || m.ScoreVersion != rating.Version {
		return false
	}
	tables, err := existingRatingTables(s.db)
	return err == nil && len(tables) == len(staticRatingTables)
}

func (s *syncer) setStaticRatingRankings() error {
	return withRatingLock(s.db, "wca_rating_sync", 0, func(conn *gorm.DB) error {
		day, err := time.Parse("wca_20060102", s.currentDB)
		if err != nil {
			return err
		}
		m, err := readRatings(s.DbPath)
		if err != nil {
			return err
		}
		if m.WCA > s.currentDB {
			return fmt.Errorf("a newer WCA export %s is already published", m.WCA)
		}
		// An invalid completion key must not survive a failed repair.
		if err := conn.Exec("DELETE FROM static_sync_dones WHERE `key`=?", ratingSyncKey).Error; err != nil {
			return err
		}
		return s.rebuildRatings(conn, m, day)
	})
}

func dropRatingWorkTables(db *gorm.DB, suffix string) error {
	var names []string
	for _, table := range staticRatingTables {
		names = append(names, table+suffix)
	}
	return db.Exec("DROP TABLE IF EXISTS " + strings.Join(names, ",")).Error
}

func (s *syncer) rebuildRatings(conn *gorm.DB, old ratingManifest, day time.Time) (err error) {
	old.Status = "building"
	old.PendingAsOf = day.Format(time.DateOnly)
	if err = old.publish(s.DbPath); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		old.Status = "failed"
		err = errors.Join(err, old.publish(s.DbPath), dropRatingWorkTables(conn, "_new"))
	}()
	// Remove staging tables left by an interrupted build, never the live ones.
	if err = dropRatingWorkTables(conn, "_new"); err != nil {
		return err
	}
	n, events, err := buildRatingSnapshot(conn, day)
	if err != nil {
		return err
	}
	next := ratingManifest{
		WCA: s.currentDB, Previous: old.WCA,
		RatingStatus: RatingStatus{
			Status: "ready", AsOf: old.PendingAsOf, ScoreVersion: rating.Version,
			RowCount: n, AvailableEvents: events, BuiltAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	}
	if next.WCA == old.WCA {
		next.Previous = old.Previous
	}
	return next.publishTables(conn, s.DbPath)
}

// RENAME TABLE switches all rating tables in a single atomic statement.
// Keep the previous tables until the API's status pointer has been replaced.
func (m ratingManifest) publishTables(db *gorm.DB, path string) error {
	existing, err := existingRatingTables(db)
	if err != nil {
		return err
	}
	if err := dropRatingWorkTables(db, "_old"); err != nil {
		return err
	}
	var promote, revert []string
	for _, table := range staticRatingTables {
		if slices.Contains(existing, table) {
			promote = append(promote, table+" TO "+table+"_old")
		}
		promote = append(promote, table+"_new TO "+table)
		revert = append(revert, table+" TO "+table+"_new")
		if slices.Contains(existing, table) {
			revert = append(revert, table+"_old TO "+table)
		}
	}
	if err := db.Exec("RENAME TABLE " + strings.Join(promote, ",")).Error; err != nil {
		return err
	}
	if err := m.publish(path); err != nil {
		return errors.Join(err, db.Exec("RENAME TABLE "+strings.Join(revert, ",")).Error)
	}
	if err := dropRatingWorkTables(db, "_old"); err != nil {
		log.Printf("rating table cleanup: %v", err)
	}
	return nil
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
	current    *ratingGeneration
	previous   *gorm.DB // keep only the old owned pool, not its score cache
	lastStatus RatingStatus
}

type ratingGeneration struct {
	WCA      string
	db       *gorm.DB
	owned    bool
	customMu sync.Mutex
	custom   *customRatings
}

func (w *wca) readGeneration() (RatingStatus, *ratingGeneration, error) {
	r := &w.ratings
	r.Lock()
	defer r.Unlock()
	m, err := readRatings(w.dbPath)
	// Keep all rating consumers on the same WCA export if the pointer is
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
	if err != nil || m.WCA == "" {
		return fallback(err)
	}
	if g := r.current; g != nil && g.WCA == m.WCA {
		// Same-day rebuilds reuse the pool but publish new scores. In-flight
		// requests can finish against their own immutable generation.
		if r.lastStatus.BuiltAt != m.BuiltAt || r.lastStatus.ScoreVersion != m.ScoreVersion {
			r.current = &ratingGeneration{WCA: g.WCA, db: g.db, owned: g.owned}
		}
		r.lastStatus = m.RatingStatus
		return m.RatingStatus, r.current, nil
	}
	db, name := w.rawDatabase()
	owned := db == nil || name != m.WCA
	if owned {
		// The API may still be on yesterday's database, or serving yesterday's
		// ratings while a new export is building. Only open that WCA database.
		db, err = gorm.Open(mysql.Open(w.dbURL+m.WCA+mysqlOtherSet), &gorm.Config{})
		if err != nil {
			return fallback(err)
		}
	}
	closeRatingDB(r.previous)
	r.previous = nil
	if r.current != nil && r.current.owned {
		r.previous = r.current.db
	}
	r.lastStatus = m.RatingStatus
	r.current = &ratingGeneration{WCA: m.WCA, db: db, owned: owned}
	return m.RatingStatus, r.current, nil
}

func (w *wca) ratingDatabase() (*gorm.DB, string) {
	_, g, _ := w.readGeneration()
	if g != nil {
		return g.db, g.WCA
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
