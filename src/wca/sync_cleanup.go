package wca

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// 评分构建中或失败时，API 仍读取 manifest.WCA。Previous 仅记录发布历史，
// 如果也一直保护它，新库就需要与两份完整的旧库同时占用磁盘。
func (s *syncer) inUse(name string, manifest ratingManifest) bool {
	return name == s.currentDB || name == s.activeDB || name == manifest.WCA
}

func expiredExport(day, cutoff string) bool {
	if len(day) != 8 || day >= cutoff {
		return false
	}
	_, err := time.Parse("20060102", day)
	return err == nil
}

func (s *syncer) clean(admin *sql.DB, manifest ratingManifest, now time.Time) error {
	// 库、ZIP 和解压目录均以导出的 UTC 日期命名，保留今天和昨天。
	cutoff := now.UTC().AddDate(0, 0, -1).Format("20060102")
	if err := errors.Join(cleanExports(s.SyncPath, ".zip", cutoff), cleanExports(s.DbPath, "", cutoff)); err != nil {
		log.Printf("failed to clean old WCA files: %v", err)
	}
	if s.currentDB == "" {
		return nil // 没有发布指针时无法确定哪些旧库可以删除。
	}

	rows, err := admin.Query("SHOW DATABASES")
	if err != nil {
		return fmt.Errorf("list databases: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("scan database name: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list databases: %w", err)
	}
	expired, err := s.expiredDatabases(names, manifest, cutoff)
	if err != nil {
		return err
	}

	var failures []error
	for _, name := range expired {
		if err := dropWCADatabase(admin, name); err != nil {
			failures = append(failures, err)
			continue
		}
		log.Printf("Dropped old WCA database: %s", name)
	}
	return errors.Join(failures...)
}

func (s *syncer) expiredDatabases(names []string, manifest ratingManifest, cutoff string) ([]string, error) {
	if !slices.Contains(names, s.currentDB) {
		return nil, fmt.Errorf("wca.txt points to missing database %s, skipping cleanup", s.currentDB)
	}
	var expired []string
	for _, name := range names {
		day, ok := strings.CutPrefix(name, "wca_")
		if !ok || !expiredExport(day, cutoff) {
			continue
		}
		if s.inUse(name, manifest) {
			log.Printf("Keeping old WCA database %s (wca.txt=%s, active=%s, ratings.json wca_db=%s)",
				name, s.currentDB, s.activeDB, manifest.WCA)
			continue
		}
		expired = append(expired, name)
	}
	return expired, nil
}

func dropWCADatabase(admin *sql.DB, name string) error {
	if _, err := time.Parse("wca_20060102", name); err != nil {
		return fmt.Errorf("invalid WCA database name %q: %w", name, err)
	}
	if _, err := admin.Exec("DROP DATABASE IF EXISTS `" + name + "`"); err != nil {
		return fmt.Errorf("drop WCA database %s: %w", name, err)
	}
	return nil
}

func cleanExports(dir, suffix, cutoff string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var failures []error
	wantDir := suffix == ""
	for _, entry := range entries {
		day, ok := strings.CutSuffix(entry.Name(), suffix)
		if !ok || entry.IsDir() != wantDir || !expiredExport(day, cutoff) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			err = os.RemoveAll(path)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
