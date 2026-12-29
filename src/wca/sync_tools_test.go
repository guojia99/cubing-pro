package wca

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/guojia99/cubing-pro/src/internel/testutil"
)

func Test_checkRemoteFileDate(t *testing.T) {

	ts, url, err := checkRemoteFileDate()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(ts)
	fmt.Println(url)
}

func TestDownloadUsesExportDayAndRetries(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Content-Length", "100") // truncated response
		}
		_, _ = w.Write([]byte("export"))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "20251223.zip")
	if err := downloadIfNeeded(path, server.URL); err == nil {
		t.Fatal("expected interrupted download")
	}
	for range 2 {
		if err := downloadIfNeeded(path, server.URL); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "export" || hits.Load() != 2 {
		t.Fatalf("data=%q err=%v hits=%d", data, err, hits.Load())
	}
}

func TestWCAImportCredentials(t *testing.T) {
	dir := t.TempDir()
	// Inspect what the client receives, then simulate a failed import.
	const client = `#!/bin/sh
set -eu
case "$*" in *test-marker*) exit 2 ;; esac
[ "$1" = '--defaults-extra-file=/dev/fd/3' ]
IFS= read -r section <&3
IFS= read -r option <&3
[ "$section" = '[client]' ]
[ "$option" = 'password="test-marker@?# $\\\""' ]
IFS= read -r sql
[ "$sql" = 'SELECT 1;' ]
echo 'import error' >&2
printf '%s\n' 'test-marker@?# $\"' >&2
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "mysql"), []byte(client), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", dir)
	file := filepath.Join(dir, "WCA export.sql")
	if err := os.WriteFile(file, []byte("SELECT 1;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := importSQLFile("wca_20261225", file, `tester:test-marker@?# $\"@tcp(127.0.0.1:3306)/`)
	if err == nil || !strings.Contains(err.Error(), "import error") || strings.Contains(err.Error(), "test-marker") {
		t.Fatalf("unexpected client error: %v", err)
	}
	if files, err := filepath.Glob(filepath.Join(dir, "*.cnf")); err != nil || len(files) != 0 {
		t.Fatalf("leftover client options: %v, %v", files, err)
	}
}

func TestWCAImportSQLFile(t *testing.T) {
	if _, err := exec.LookPath("mysql"); err != nil {
		t.Skip("mysql client required for the SQL import test")
	}
	db := testutil.OpenMySQL(t)
	var name string
	if err := db.Raw("SELECT DATABASE()").Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "WCA export.sql")
	const sql = "CREATE TABLE imported (id INT PRIMARY KEY);\nINSERT INTO imported VALUES (42);\n"
	if err := os.WriteFile(file, []byte(sql), 0600); err != nil {
		t.Fatal(err)
	}
	if err := importSQLFile(name, file, os.Getenv("CUBING_TEST_MYSQL_DSN")); err != nil {
		t.Fatal(err)
	}
	var id int
	if err := db.Raw("SELECT id FROM imported").Scan(&id).Error; err != nil || id != 42 {
		t.Fatalf("imported id=%d, err=%v", id, err)
	}
}

func Test_extractZipToDb(t *testing.T) {
	filePath := "/home/guojia/worker/code/cube/cubing-pro/20251223.zip"
	dbPath := "/home/guojia/worker/code/cube/cubing-pro"
	targetDir, err := extractZipToDb(filePath, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(targetDir)
}
