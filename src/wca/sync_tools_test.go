package wca

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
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

func Test_extractZipToDb(t *testing.T) {
	filePath := "/home/guojia/worker/code/cube/cubing-pro/20251223.zip"
	dbPath := "/home/guojia/worker/code/cube/cubing-pro"
	targetDir, err := extractZipToDb(filePath, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(targetDir)
}
