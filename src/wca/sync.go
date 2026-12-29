package wca

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

const syncUrl = "https://www.worldcubeassociation.org/export/results/v2/sql"
const mysqlOtherSet = "?charset=utf8mb4&parseTime=True&loc=Local"

type syncer struct {
	DbPath    string
	SyncPath  string
	DbURL     string
	currentDB string // wca.txt 指向的库
	activeDB  string // 本进程仍在使用的库，可能尚未跟上 wca.txt

	db *gorm.DB
}

func (s *syncer) init() error {
	txtPath := filepath.Join(s.DbPath, "wca.txt")
	data, err := os.ReadFile(txtPath)
	if err == nil {
		s.currentDB = strings.TrimSpace(string(data))
		if _, err := time.Parse("wca_20060102", s.currentDB); err != nil {
			return fmt.Errorf("invalid WCA database in %s: %w", txtPath, err)
		}
	} else if os.IsNotExist(err) {
		s.currentDB = ""
	} else {
		return err
	}

	if err := os.MkdirAll(s.SyncPath, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create sync path %s: %w", s.SyncPath, err)
	}
	if err := os.MkdirAll(s.DbPath, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create db path %s: %w", s.DbPath, err)
	}

	return nil
}

func (s *syncer) syncFileAndSyncToDb(admin *sql.DB, manifest ratingManifest) error {
	ts, url, err := checkRemoteFileDate()
	if err != nil {
		return fmt.Errorf("check remote date failed: %w", err)
	}
	remoteDay := ts.UTC().Format("20060102")
	targetDBName := "wca_" + remoteDay
	log.Printf("Remote WCA export date: %s, target DB: %s", remoteDay, targetDBName)

	// 导出未更新时仍会补跑静态任务，不回退到更旧的库。
	if s.currentDB >= targetDBName {
		log.Printf("Already using %s, skipping import.", s.currentDB)
		_, _, err = s.getCurrentDatabase()
		return err
	}
	if s.inUse(targetDBName, manifest) {
		return fmt.Errorf("refusing to replace active WCA database %s", targetDBName)
	}

	zipPath := filepath.Join(s.SyncPath, remoteDay+".zip")
	if err := downloadIfNeeded(zipPath, url); err != nil {
		return fmt.Errorf("download failed: %w", err)
	}

	extractDir := filepath.Join(s.DbPath, remoteDay)
	if _, err = os.Stat(extractDir); os.IsNotExist(err) {
		log.Printf("Extracting %s to %s...", zipPath, extractDir)
		_, err = extractZipToDb(zipPath, s.DbPath)
		if err != nil {
			return fmt.Errorf("extract failed: %w", err)
		}
	}

	sqlFile := filepath.Join(extractDir, "WCA_export.sql")
	if _, err = os.Stat(sqlFile); os.IsNotExist(err) {
		return fmt.Errorf("WCA_export.sql not found in %s", extractDir)
	}
	log.Printf("start remove mysql version comments db file: %s", sqlFile)
	if err = cleanSQLWithSed(sqlFile); err != nil {
		return fmt.Errorf("failed to clean SQL comments: %w", err)
	}
	log.Printf("success remove mysql version comments db file: %s", sqlFile)
	return s.importDatabase(admin, targetDBName, sqlFile)
}

func (s *syncer) importDatabase(admin *sql.DB, targetDBName, sqlFile string) (err error) {
	// 只重建未发布的目标库。首次安装没有可信的 wca.txt 时，不覆盖已有库。
	if s.currentDB != "" {
		if err = dropWCADatabase(admin, targetDBName); err != nil {
			return err
		}
	}
	if _, err = admin.Exec(fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", targetDBName)); err != nil {
		return fmt.Errorf("failed to create DB %s: %w", targetDBName, err)
	}
	// 导入、建索引或发布指针失败时，立即释放本轮创建的库。
	defer func() {
		if err != nil {
			err = errors.Join(err, dropWCADatabase(admin, targetDBName))
		}
	}()
	if err = importSQLFile(targetDBName, sqlFile, s.DbURL); err != nil {
		return fmt.Errorf("import SQL failed: %w", err)
	}

	log.Printf("Starting to add indexes to %s...", targetDBName)
	if err = s.syncAddIndex(targetDBName, syncWcaDbIndex); err != nil {
		return fmt.Errorf("index creation failed: %w", err)
	}

	db, err := openWCADatabase(s.DbURL, targetDBName)
	if err != nil {
		return err
	}
	if err := writeWCAPointer(s.DbPath, "wca.txt", []byte(targetDBName)); err != nil {
		closeWCADatabase(db)
		return fmt.Errorf("failed to update wca.txt: %w", err)
	}
	s.db, s.currentDB = db, targetDBName
	log.Printf("Successfully synced to database: %s", targetDBName)
	return nil
}

func openWCADatabase(url, name string) (*gorm.DB, error) {
	return gorm.Open(mysql.Open(url+name+mysqlOtherSet), &gorm.Config{})
}

func closeWCADatabase(db *gorm.DB) {
	if db != nil {
		if pool, err := db.DB(); err == nil {
			_ = pool.Close()
		}
	}
}

func (s *syncer) getCurrentDatabase() (*gorm.DB, string, error) {
	if s.currentDB == "" {
		return nil, "", fmt.Errorf("no current database set")
	}
	db, err := openWCADatabase(s.DbURL, s.currentDB)
	s.db = db
	return db, s.currentDB, err
}

func (s *syncer) sync() error {
	if err := s.init(); err != nil {
		return fmt.Errorf("init failed: %w", err)
	}
	manifest, err := readRatings(s.DbPath)
	if err != nil {
		return fmt.Errorf("read WCA ratings before cleanup: %w", err)
	}
	admin, err := sql.Open("mysql", s.DbURL+mysqlOtherSet)
	if err != nil {
		return fmt.Errorf("open WCA MySQL: %w", err)
	}
	defer admin.Close()

	// 在访问远端和创建新库之前回收空间，远端不可用或导入失败也能清理。
	if err := s.clean(admin, manifest, time.Now()); err != nil {
		return fmt.Errorf("clean old WCA databases: %w", err)
	}
	if err := s.syncFileAndSyncToDb(admin, manifest); err != nil {
		return fmt.Errorf("sync failed: %w", err)
	}

	if err := s.syncStatics(); err != nil {
		log.Printf("failed to sync statics: %v", err)
	}

	return nil
}

//中文索引需要
//[mysqld]
//character-set-server = utf8mb4
//collation-server = utf8mb4_unicode_ci
//ft_min_word_len = 1
//ngram_token_size = 1   # 支持单字分词

const syncWcaDbIndex = `
ALTER TABLE persons ADD INDEX idx_wca_id (wca_id);

-- 全文索引 + 中文查询
ALTER TABLE persons ADD FULLTEXT(name) WITH PARSER ngram; 

-- 比赛表
CREATE INDEX idx_country_id ON competitions (country_id);
CREATE INDEX idx_year ON competitions (year);

-- 排名表
CREATE INDEX idx_person_event ON ranks_single (person_id);
CREATE INDEX idx_person_event ON ranks_average (person_id);

CREATE INDEX idx_event ON ranks_single(event_id);
CREATE INDEX idx_event ON ranks_average(event_id);

CREATE INDEX idx_event_world_rank ON ranks_single (event_id, world_rank);
CREATE INDEX idx_event_world_rank ON ranks_average (event_id, world_rank);
CREATE INDEX idx_event_continent_rank ON ranks_single (event_id, continent_rank);
CREATE INDEX idx_event_continent_rank ON ranks_average (event_id, continent_rank);
CREATE INDEX idx_event_country_rank ON ranks_single (event_id, country_rank);
CREATE INDEX idx_event_country_rank ON ranks_average (event_id, country_rank);

-- 按比赛、项目、轮次、是否加试及把次查找公开打乱
CREATE INDEX idx_summary_scramble ON scrambles (competition_id, event_id, round_type_id, is_extra, scramble_num);

-- 成绩详情表
CREATE INDEX idx_result_id ON result_attempts (result_id);

-- 成绩表
CREATE INDEX idx_comp_id ON results (competition_id);
CREATE INDEX idx_person_id ON results (person_id);
CREATE INDEX idx_event_id ON results (event_id);

--- 成绩表 用于全部成绩计算
CREATE INDEX idx_event_best ON results (event_id, best);
CREATE INDEX idx_event_avg ON results (event_id, average);
CREATE INDEX idx_event_country_best ON results (event_id, person_country_id, best);
CREATE INDEX idx_event_country_avg ON results (event_id, person_country_id, average);

`

func (s *syncer) syncAddIndex(dbName string, indexData string) error {
	// 让连接池内的每条连接都指向新库，避免依赖单条连接的 USE 状态。
	db, err := openWCADatabase(s.DbURL, dbName)
	if err != nil {
		return fmt.Errorf("failed to connect for indexing: %w", err)
	}
	defer closeWCADatabase(db)

	// 分割多条 SQL 语句（确保每条独立执行，避免 multiStatements 风险）
	statements := strings.Split(indexData, "\n")
	for _, stmt := range statements {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" || strings.HasPrefix(stmt, "--") {
			continue
		}
		log.Printf("Syncing WCA index: %s", stmt)
		if err = db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("failed to execute index statement [%s]: %w", stmt, err)
		}
	}

	log.Printf("Successfully added all indexes to database: %s", dbName)
	return nil
}

// Keep the immutable rank cache and roster responses across hourly checks.
func (w *wca) useDatabase(db *gorm.DB, name string) {
	w.dbMutex.Lock()
	if w.db != nil && w.dbName == name {
		same := w.db == db
		w.dbMutex.Unlock()
		if !same {
			closeWCADatabase(db)
		}
		return
	}
	w.db, w.dbName = db, name
	w.dbMutex.Unlock()
	go w.maintainDiyRankingMonthlyIndex(db, time.Minute)
}

func (w *wca) syncAndReload() {
	log.Print("Starting automatic WCA database sync")
	if err := w.SyncStatic(); err != nil {
		log.Printf("failed to sync WCA db: %v", err)
	}
	w.updateDb()
}

// 仅自动同步延迟启动。串行执行，避免耗时的导入相互重叠。
func runSyncLoop(ctx context.Context, run func()) {
	const initialDelay = 15 * time.Minute
	const interval = time.Hour
	firstCheck := time.Now().Add(initialDelay)
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()
	log.Printf("WCA database auto-sync enabled, first check at %s, interval %s", firstCheck.Format(time.RFC3339), interval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(interval)
			run()
		}
	}
}

// CurrentDatabase returns the active WCA database, which can change after a sync.
func CurrentDatabase(client WCA) *gorm.DB {
	if w, ok := client.(*wca); ok && w != nil {
		return w.currentDB()
	}
	return nil
}

func (w *wca) updateDb() {
	txtPath := filepath.Join(w.dbPath, "wca.txt")
	wcaDbStr, err := os.ReadFile(txtPath)
	if err != nil {
		return
	}
	name := strings.TrimSpace(string(wcaDbStr))
	w.dbMutex.RLock()
	current := w.db != nil && name == w.dbName
	w.dbMutex.RUnlock()
	if name == "" || current {
		return
	}

	db, err := openWCADatabase(w.dbURL, name)
	if err != nil {
		return
	}

	w.useDatabase(db, name)
}

func (w *wca) updateDbLoop() {
	ticker := time.NewTicker(time.Hour * 1)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			w.updateDb()
		}
	}
}
