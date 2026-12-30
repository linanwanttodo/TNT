// 文件说明：TNT 运维命令行工具，提供备份、恢复、用户导出与数据统计子命令。
package main

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"

	// 引入纯 Go 的 SQLite 驱动，用于数据库快照与统计查询。
	_ "modernc.org/sqlite"
)

// dbFileName 是数据目录中 SQLite 数据库的固定文件名。
const dbFileName = "barezen.db"

// usage 打印命令行用法说明。
func usage() {
	fmt.Fprintf(os.Stderr, `用法：tool [全局选项] <子命令> [选项] [参数]

全局选项：
  -data <目录>              数据目录（默认取环境变量 BAREZEN_DATA_DIR，否则 ./data）

子命令：
  backup [-out <目录>]      备份数据库与数据目录为带时间戳的 tar.gz
  restore <归档文件> [-force] 从备份归档恢复数据目录（非空目录需 -force，旧目录会被重命名保留）
  export-users [输出文件.csv] 导出用户列表为 CSV（省略或使用 - 时写到标准输出）
  stats                     输出数据统计信息
`)
}

// main 解析参数并分发到对应子命令。
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

// run 解析全局 -data 选项后调用具体子命令。
func run(args []string) error {
	dataDir := strings.TrimSpace(os.Getenv("BAREZEN_DATA_DIR"))
	if dataDir == "" {
		dataDir = "data"
	}
	// 先从任意位置提取全局 -data 选项，允许写在子命令前或后。
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-data" || arg == "--data" {
			if i+1 >= len(args) {
				return errors.New("-data 缺少目录参数")
			}
			dataDir = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(arg, "-data=") || strings.HasPrefix(arg, "--data=") {
			dataDir = arg[strings.Index(arg, "=")+1:]
			continue
		}
		rest = append(rest, arg)
	}
	if len(rest) == 0 {
		usage()
		return errors.New("缺少子命令")
	}
	// 按子命令分发。
	switch rest[0] {
	case "backup":
		return cmdBackup(dataDir, rest[1:])
	case "restore":
		return cmdRestore(dataDir, rest[1:])
	case "export-users":
		return cmdExportUsers(dataDir, rest[1:])
	case "stats":
		return runStats(dataDir, os.Stdout)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("未知子命令: %s", rest[0])
	}
}

// cmdBackup 解析 backup 子命令参数并执行备份。
func cmdBackup(dataDir string, args []string) error {
	outDir := "."
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-out" || arg == "--out":
			if i+1 >= len(args) {
				return errors.New("-out 缺少目录参数")
			}
			outDir = args[i+1]
			i++
		case strings.HasPrefix(arg, "-out=") || strings.HasPrefix(arg, "--out="):
			outDir = arg[strings.Index(arg, "=")+1:]
		default:
			return fmt.Errorf("backup 不支持的参数: %s", arg)
		}
	}
	archive, err := runBackup(dataDir, outDir)
	if err != nil {
		return err
	}
	fmt.Println("备份完成:", archive)
	return nil
}

// cmdRestore 解析 restore 子命令参数并执行恢复。
func cmdRestore(dataDir string, args []string) error {
	force := false
	archive := ""
	for _, arg := range args {
		switch {
		case arg == "-force" || arg == "--force":
			force = true
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("restore 不支持的参数: %s", arg)
		case archive == "":
			archive = arg
		default:
			return fmt.Errorf("restore 只接受一个归档文件参数: %s", arg)
		}
	}
	if archive == "" {
		return errors.New("用法: restore <归档文件> [-force]")
	}
	if err := runRestore(archive, dataDir, force); err != nil {
		return err
	}
	fmt.Printf("恢复完成: %s -> %s\n", archive, dataDir)
	return nil
}

// cmdExportUsers 解析 export-users 子命令参数并导出用户 CSV。
func cmdExportUsers(dataDir string, args []string) error {
	outPath := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-o" || arg == "--out":
			if i+1 >= len(args) {
				return errors.New("-o 缺少文件参数")
			}
			outPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "-o=") || strings.HasPrefix(arg, "--out="):
			outPath = arg[strings.Index(arg, "=")+1:]
		case arg == "-":
			outPath = "-"
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("export-users 不支持的参数: %s", arg)
		case outPath == "":
			outPath = arg
		default:
			return fmt.Errorf("export-users 只接受一个输出文件参数: %s", arg)
		}
	}
	return runExportUsers(dataDir, outPath)
}

// runBackup 将数据目录打包为带时间戳的 tar.gz 归档，返回归档路径。
func runBackup(dataDir, outDir string) (string, error) {
	// 校验数据目录存在且为目录。
	info, err := os.Stat(dataDir)
	if err != nil {
		return "", fmt.Errorf("数据目录不可用: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("数据目录不是目录: %s", dataDir)
	}
	if strings.TrimSpace(outDir) == "" {
		outDir = "."
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("创建备份输出目录失败: %w", err)
	}
	// 为 SQLite 数据库生成一致性快照，避免直接拷贝 WAL 模式下的活跃文件。
	tmpDir, err := os.MkdirTemp("", "barezen-backup-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	snapshotPath := filepath.Join(tmpDir, dbFileName)
	dbPath := filepath.Join(dataDir, dbFileName)
	hasDB := false
	if _, err := os.Stat(dbPath); err == nil {
		hasDB = true
		if err := snapshotSQLite(dbPath, snapshotPath); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("检查数据库文件失败: %w", err)
	}
	// 文件名包含到秒的时间戳，若同一秒内重复备份则追加序号避免覆盖。
	stamp := time.Now().Format("20060102-150405")
	archivePath := uniqueArchivePath(filepath.Join(outDir, "backup-"+stamp+".tar.gz"))
	f, err := os.Create(archivePath)
	if err != nil {
		return "", fmt.Errorf("创建归档文件失败: %w", err)
	}
	// 发生错误时删除不完整的归档文件。
	success := false
	defer func() {
		if !success {
			_ = os.Remove(archivePath)
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	// 写入数据库快照。
	if hasDB {
		if err := addFileToTar(tw, snapshotPath, dbFileName); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			_ = f.Close()
			return "", err
		}
	}
	// 遍历数据目录，归档除活跃数据库文件以外的全部内容。
	walkErr := filepath.WalkDir(dataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dataDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := filepath.ToSlash(rel)
		// 跳过根目录下的数据库及 WAL/SHM/journal 文件，数据库已用快照代替。
		if name == dbFileName || name == dbFileName+"-wal" || name == dbFileName+"-shm" || name == dbFileName+"-journal" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		if d.IsDir() {
			hdr.Name = name + "/"
			return tw.WriteHeader(hdr)
		}
		// 仅归档普通文件，跳过符号链接、设备等特殊文件。
		if !fi.Mode().IsRegular() {
			return nil
		}
		hdr.Name = name
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, in)
		_ = in.Close()
		return copyErr
	})
	closeTarErr := tw.Close()
	closeGzErr := gz.Close()
	closeFileErr := f.Close()
	if walkErr != nil {
		return "", fmt.Errorf("打包数据目录失败: %w", walkErr)
	}
	if closeTarErr != nil {
		return "", closeTarErr
	}
	if closeGzErr != nil {
		return "", closeGzErr
	}
	if closeFileErr != nil {
		return "", closeFileErr
	}
	success = true
	return archivePath, nil
}

// snapshotSQLite 使用 VACUUM INTO 为 SQLite 数据库生成一致的只读快照。
func snapshotSQLite(src, dst string) error {
	dsn := "file:" + src + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// VACUUM INTO 会读取完整一致的数据库快照写入目标文件，兼容 WAL 模式。
	if _, err := db.Exec(`VACUUM INTO ?`, dst); err != nil {
		return fmt.Errorf("生成数据库快照失败: %w", err)
	}
	return nil
}

// addFileToTar 将单个文件按指定归档名写入 tar。
func addFileToTar(tw *tar.Writer, srcPath, name string) error {
	fi, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	hdr, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	hdr.Name = name
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(tw, in)
	return err
}

// uniqueArchivePath 在目标路径已存在时追加 -1、-2 等序号。
func uniqueArchivePath(p string) string {
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}
	base := strings.TrimSuffix(p, ".tar.gz")
	for i := 1; i < 1000; i++ {
		candidate := base + "-" + strconv.Itoa(i) + ".tar.gz"
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return base + "-" + strconv.FormatInt(time.Now().UnixNano(), 10) + ".tar.gz"
}

// runRestore 将归档解压到数据目录；非空目录在未指定 force 时拒绝覆盖。
func runRestore(archive, dataDir string, force bool) error {
	if _, err := os.Stat(archive); err != nil {
		return fmt.Errorf("归档文件不可用: %w", err)
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	parent := filepath.Dir(absData)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("创建数据目录父目录失败: %w", err)
	}
	// 先在目标同级的临时目录解压，校验通过后再整体替换，避免半途失败破坏现有数据。
	tmpDir, err := os.MkdirTemp(parent, ".restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	if err := extractArchive(archive, tmpDir); err != nil {
		return err
	}
	// 检查目标数据目录状态。
	info, statErr := os.Stat(absData)
	if statErr == nil {
		if !info.IsDir() {
			return fmt.Errorf("目标路径已存在且不是目录: %s", absData)
		}
		entries, err := os.ReadDir(absData)
		if err != nil {
			return fmt.Errorf("读取目标数据目录失败: %w", err)
		}
		if len(entries) > 0 {
			if !force {
				return fmt.Errorf("数据目录 %s 非空；如需覆盖请加 -force（旧目录会被重命名保留）", absData)
			}
			// 将旧数据目录重命名保留，便于回滚。
			backupName := absData + ".pre-restore-" + time.Now().Format("20060102-150405")
			if err := os.Rename(absData, backupName); err != nil {
				return fmt.Errorf("保留旧数据目录失败: %w", err)
			}
			fmt.Fprintln(os.Stderr, "已保留原数据目录:", backupName)
		} else if err := os.Remove(absData); err != nil {
			return fmt.Errorf("移除空数据目录失败: %w", err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if err := os.Rename(tmpDir, absData); err != nil {
		return fmt.Errorf("写入数据目录失败: %w", err)
	}
	return nil
}

// extractArchive 安全解压 tar.gz 到目标目录，拒绝路径穿越与特殊文件。
func extractArchive(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return fmt.Errorf("打开归档文件失败: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("读取 gzip 归档失败: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("读取归档条目失败: %w", err)
		}
		// 清理并校验条目路径，防止 ../ 等路径穿越。
		clean := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if clean == "." || clean == "" {
			continue
		}
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("归档包含不安全路径: %s", hdr.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(clean))
		// 确认最终路径仍位于目标目录内。
		rel, err := filepath.Rel(dest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("归档包含不安全路径: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o755
			}
			if err := os.MkdirAll(target, mode); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o600
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			// 忽略目录与普通文件之外的类型，避免恢复符号链接或设备节点。
			continue
		}
	}
	return nil
}

// runExportUsers 导出全部用户到 CSV 文件或标准输出。
func runExportUsers(dataDir, outPath string) error {
	// 使用存储层打开数据库，自动完成迁移与旧数据导入。
	db, err := tntstore.Open(dataDir)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer db.Close()
	users, err := db.ListUsers()
	if err != nil {
		return fmt.Errorf("读取用户列表失败: %w", err)
	}
	var w io.Writer = os.Stdout
	if outPath != "" && outPath != "-" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("创建 CSV 文件失败: %w", err)
		}
		defer f.Close()
		w = f
	}
	cw := csv.NewWriter(w)
	// 表头不包含密码哈希等敏感字段。
	if err := cw.Write([]string{"email", "name", "plan", "disabled", "verified", "created_at", "created_at_iso", "installation_ids"}); err != nil {
		return err
	}
	for _, u := range users {
		createdISO := ""
		if u.CreatedAt > 0 {
			createdISO = time.Unix(u.CreatedAt, 0).UTC().Format(time.RFC3339)
		}
		row := []string{
			u.Email,
			u.Name,
			u.Plan,
			strconv.FormatBool(u.Disabled),
			strconv.FormatBool(u.Verified),
			strconv.FormatInt(u.CreatedAt, 10),
			createdISO,
			strings.Join(u.InstallationIDs, ";"),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	// 进度信息写到标准错误，避免污染输出到标准输出的 CSV。
	fmt.Fprintf(os.Stderr, "已导出 %d 个用户\n", len(users))
	return nil
}

// statTable 描述统计输出中需要计数的数据表。
type statTable struct {
	label string
	table string
}

// statTables 是 stats 子命令统计的已知数据表列表。
var statTables = []statTable{
	{"用户", "users"},
	{"会话", "sessions"},
	{"消息轮次", "turns"},
	{"配对与推送设备", "devices"},
	{"配对码", "pairing_codes"},
	{"OAuth 设备码", "oauth_device_codes"},
	{"遥测事件", "telemetry_events"},
	{"反馈", "feedback"},
	{"自动化任务", "automations"},
	{"自动化执行记录", "automation_runs"},
	{"推送队列", "push_queue"},
}

// runStats 打开数据库并输出各表行数、数据库版本与数据目录占用信息。
func runStats(dataDir string, w io.Writer) error {
	dbPath := filepath.Join(dataDir, dbFileName)
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("数据库文件不可用: %w", err)
	}
	// 以普通读写方式打开以便在 WAL 模式下自动恢复，仅执行只读查询。
	dsn := "file:" + dbPath + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("读取 schema 版本失败: %w", err)
	}
	fmt.Fprintf(w, "数据目录: %s\n", dataDir)
	fmt.Fprintf(w, "数据库文件: %s (%d 字节)\n", dbPath, fileSize(dbPath))
	total, count := dirUsage(dataDir)
	fmt.Fprintf(w, "数据目录占用: %d 字节（%d 个文件）\n", total, count)
	fmt.Fprintf(w, "schema 版本: %d\n", version)
	// 逐表检查存在性并统计行数。
	for _, st := range statTables {
		var count int64
		var exists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, st.table).Scan(&exists); err != nil {
			return fmt.Errorf("检查数据表 %s 失败: %w", st.table, err)
		}
		if exists > 0 {
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + st.table).Scan(&count); err != nil {
				return fmt.Errorf("统计数据表 %s 失败: %w", st.table, err)
			}
		}
		fmt.Fprintf(w, "%s: %d\n", st.label, count)
	}
	return nil
}

// fileSize 返回单个文件大小，读取失败时返回 0。
func fileSize(p string) int64 {
	info, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return info.Size()
}

// dirUsage 递归统计目录内普通文件的总大小与数量。
func dirUsage(dir string) (int64, int) {
	var total int64
	var count int
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
			count++
		}
		return nil
	})
	return total, count
}
