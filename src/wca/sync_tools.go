package wca

import (
	"archive/zip"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	drivermysql "github.com/go-sql-driver/mysql"
	"github.com/guojia99/cubing-pro/src/robot/qq_bot/Better-Bot-Go/log"
)

// The next cleanup relies on both pointers. A failed write must leave the
// previously published file intact, including when the filesystem is full.
func writeWCAPointer(path, name string, data []byte) error {
	f, err := os.CreateTemp(path, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(path, name))
}

// checkRemoteFileDate 从重定向后的 URL 中提取日期（YYYYMMDD）
func checkRemoteFileDate() (ts time.Time, url string, err error) {
	client := &http.Client{}
	resp, err := client.Get(syncUrl)
	if err != nil {
		return time.Time{}, "", err
	}
	defer resp.Body.Close()

	finalURL := resp.Request.URL.String()
	parts := strings.Split(finalURL, "/")
	filename := parts[len(parts)-1]
	re := regexp.MustCompile(`(\d{8}T\d{6}Z)`)

	matches := re.FindStringSubmatch(filename)
	if len(matches) < 2 {
		return time.Time{}, finalURL, fmt.Errorf("no timestamp found in URL")
	}
	timestampStr := matches[1]
	ts, err = time.Parse("20060102T150405Z", timestampStr)

	return ts, finalURL, err
}

// Use the export's UTC date for both the ZIP and the extracted directory.
// Publish only a complete download so the next hourly check can retry a failure.
func downloadIfNeeded(targetFile, fileURL string) error {
	if _, err := os.Stat(targetFile); err == nil || !os.IsNotExist(err) {
		return err
	}
	resp, err := http.Get(fileURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP error: %s", resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(targetFile), "download_*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, copyErr := io.Copy(tmp, resp.Body)
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), targetFile)
}

// extractFile 解压单个 ZIP 条目到目标目录
func extractFile(f *zip.File, targetDir string) error {
	// 检查是否为目录（有些 ZIP 条目是目录）
	if f.FileInfo().IsDir() {
		dirPath := filepath.Join(targetDir, f.Name)
		return os.MkdirAll(dirPath, f.Mode())
	}

	// 安全性：防止路径穿越（例如 ../../etc/passwd）
	if containsDotDot(f.Name) {
		return fmt.Errorf("invalid file path in zip (contains '..'): %s", f.Name)
	}

	// 构造完整输出路径
	outPath := filepath.Join(targetDir, f.Name)

	// 确保父目录存在
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return err
	}

	// 打开 ZIP 中的文件
	inFile, err := f.Open()
	if err != nil {
		return err
	}
	defer inFile.Close()

	// 创建目标文件
	outFile, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	defer outFile.Close()

	// 复制内容
	_, err = io.Copy(outFile, inFile)
	return err
}

// containsDotDot 检查路径是否包含 ".."（防止 zip slip 攻击）
func containsDotDot(v string) bool {
	if !filepath.IsAbs(v) {
		v = filepath.Clean(v)
	}
	return filepath.HasPrefix(v, "..") || v == ".."
}

// extractZipToDb 解压 zip 文件到 dbPath/YYYYMMDD/
func extractZipToDb(fileName, dbPath string) (targetDir string, err error) {
	// 1. 从 fileName 提取日期（如 /data/wca/20251223.zip → 20251223）
	base := filepath.Base(fileName)
	re := regexp.MustCompile(`^(\d{8})\.zip$`)
	matches := re.FindStringSubmatch(base)
	if len(matches) < 2 {
		err = fmt.Errorf("filename does not match YYYYMMDD.zip pattern: %s", fileName)
		return
	}
	dateStr := matches[1]

	// 2. 构造目标解压目录
	targetDir = filepath.Join(dbPath, dateStr)

	// 3. 如果目录已存在，可选择跳过或覆盖。这里我们先清理（可选）
	if _, err = os.Stat(targetDir); err == nil {
		_ = os.RemoveAll(targetDir)
	}

	// 4. 创建目标目录
	if err = os.MkdirAll(targetDir, 0755); err != nil {
		return
	}

	// 5. 打开 ZIP 文件
	r, err := zip.OpenReader(fileName)
	if err != nil {
		return
	}
	defer r.Close()

	// 6. 遍历 ZIP 中的每个文件并解压
	for _, f := range r.File {
		if err = extractFile(f, targetDir); err != nil {
			err = fmt.Errorf("failed to extract file %s: %w", f.Name, err)
			return
		}
	}

	fmt.Printf("Successfully extracted %s to %s\n", fileName, targetDir)
	return
}

func isSameUTCDay(t1, t2 time.Time) bool {
	return t1.UTC().Truncate(24 * time.Hour).Equal(t2.UTC().Truncate(24 * time.Hour))
}

// 直接用标准输入导入 SQL，避免把配置拼进 shell 命令或日志。
func importSQLFile(dbName, sqlFile, dsn string) error {
	cfg, err := drivermysql.ParseDSN(dsn)
	if err != nil || cfg.User == "" || cfg.Net != "tcp" {
		return fmt.Errorf("invalid WCA MySQL TCP DSN")
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return fmt.Errorf("invalid WCA MySQL address")
	}
	input, err := os.Open(sqlFile)
	if err != nil {
		return err
	}
	defer input.Close()

	args := []string{"--protocol=TCP", "--user=" + cfg.User, "--host=" + host, "--port=" + port, dbName}
	var options *os.File
	if cfg.Passwd != "" {
		// 在写入前移除临时文件的目录项。即使导入进程被强制终止也不会留下密码文件。
		options, err = os.CreateTemp("", "wca-mysql-*.cnf")
		if err != nil {
			return err
		}
		defer options.Close()
		if err := os.Remove(options.Name()); err != nil {
			return err
		}
		escape := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "\b", `\b`)
		if _, err := fmt.Fprintf(options, "[client]\npassword=\"%s\"\n", escape.Replace(cfg.Passwd)); err != nil {
			return err
		}
		if _, err := options.Seek(0, io.SeekStart); err != nil {
			return err
		}
		// ExtraFiles 的第一个文件在子进程中为 fd 3。MySQL 要求此选项排在最前。
		args = append([]string{"--defaults-extra-file=/dev/fd/3"}, args...)
	}
	cmd := exec.Command("mysql", args...)
	if options != nil {
		cmd.ExtraFiles = []*os.File{options}
	}
	cmd.Stdin = input
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := stderr.String()
		if cfg.Passwd != "" {
			message = strings.ReplaceAll(message, cfg.Passwd, "[redacted]")
		}
		if message = strings.TrimSpace(message); message != "" {
			return fmt.Errorf("mysql import failed: %w: %s", err, message)
		}
		return fmt.Errorf("mysql import failed: %w", err)
	}
	return nil
}

// cleanSQLWithSed 执行: sed -i 's|/\*M![^*]*\*/||g' <sqlFile>
// 兼容 macOS (-i 后需跟空字符串) 和 Linux
func cleanSQLWithSed(sqlFile string) error {
	var args []string
	if runtime.GOOS == "darwin" {
		// macOS 需要空字符串
		args = []string{"-i", "", `s|/\*M![^*]*\*/||g`, sqlFile}
	} else {
		// Linux/Windows 等不需要
		args = []string{"-i", `s|/\*M![^*]*\*/||g`, sqlFile}
	}

	cmd := exec.Command("sed", args...)
	log.Infof("running sed: %s", cmd.String())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("sed command failed: %w, output: %s", err, string(out))
	}
	return nil
}
