package export

// 导出文件归属登记（任务 7.1）。
//
// 背景：`/exports/:filename` 下载接口此前仅校验登录态，文件名含时间戳可枚举，
// 多用户部署下用户 A 能下载用户 B 的报告（含数据明细）。
// 方案（能力 URL + 归属登记双保险）：
//   1. SanitizeFileName 追加随机后缀，URL 不可枚举；
//   2. 生成成功后在 exports/.owners/<相对路径>.owner 落地归属用户 ID（目录结构与导出文件镜像），
//      下载侧比对当前用户，不符返回与「文件不存在」一致的 404（避免探测）；
//   3. 无归属记录的历史文件按兼容策略放行，随 7 天清理淘汰；
//   4. 清理任务同时清理孤儿 .owner 记录（CleanupOrphanOwners）。
//
// 导出文件按「用户/日期」归档（users/<用户段>/<YYYYMMDD>/），
// 因此归属记录与校验统一使用「相对导出根的路径」，扁平文件落盘时退化为纯文件名。

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const exportsURLPrefix = "/exports/"

// ValidExportRelPath 校验相对导出根的路径：
// 不允许空路径、目录穿越、绝对路径、盘符、空段，也不允许隐藏/保留目录（.meta/.owners/.codegen）。
func ValidExportRelPath(rel string) bool {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return false
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") || strings.Contains(rel, ":") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		if strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

// ownerFilePath 返回相对路径对应的归属记录路径（含目录，镜像导出目录结构）。
func ownerFilePath(relPath string) string {
	rel := strings.TrimSuffix(filepath.ToSlash(relPath), "/")
	return filepath.Join(ownersDir(), filepath.FromSlash(rel)+".owner")
}

// safeExportBaseName 校验文件名是「纯文件名」（无目录成分），防止归属记录写入逃逸。
func safeExportBaseName(fileName string) bool {
	if fileName == "" || strings.ContainsAny(fileName, `/\`) || strings.Contains(fileName, "..") {
		return false
	}
	return true
}

// RecordExportOwnerByURL 记录导出文件归属（url 形如 /exports/users/u1/20261214/xxx.docx）。
// userID 为空（无用户上下文的本地/旁路调用）时跳过登记：下载侧按兼容策略放行。
func RecordExportOwnerByURL(url, userID string) {
	rel := strings.TrimPrefix(url, exportsURLPrefix)
	if rel == url { // 非 /exports/ 前缀，无法定位文件
		return
	}
	rel = strings.TrimPrefix(rel, "/")
	userID = strings.TrimSpace(userID)
	if userID == "" || !ValidExportRelPath(rel) {
		return
	}
	target := ownerFilePath(rel)
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		log.Printf("[ExportOwner] 创建归属目录失败 - err=%v\n", err)
		return
	}
	if err := os.WriteFile(target, []byte(userID), 0644); err != nil {
		log.Printf("[ExportOwner] 写入归属记录失败 - file=%s, err=%v\n", rel, err)
	}
}

// CheckExportAccess 校验用户能否下载指定导出文件（relPath 为相对导出根的路径）。
// 返回 (allowed, known)：known=false 表示无归属记录（历史文件/经典导出链路/其他模块产物），
// 调用方应按兼容策略放行。
func CheckExportAccess(relPath, userID string) (allowed bool, known bool) {
	if !ValidExportRelPath(relPath) {
		return false, false
	}
	data, err := os.ReadFile(ownerFilePath(relPath))
	if err != nil {
		return false, false
	}
	owner := strings.TrimSpace(string(data))
	if owner == "" {
		return false, false
	}
	return owner == strings.TrimSpace(userID), true
}

// CleanupOrphanOwners 清理孤儿归属记录（对应导出文件已被删除/清理），并回收空目录。
// 由导出目录清理任务调用。
func CleanupOrphanOwners() {
	root := ownersDir()
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root {
				dirs = append(dirs, p)
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".owner") {
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		rel = strings.TrimSuffix(filepath.ToSlash(rel), ".owner")
		if !ValidExportRelPath(rel) {
			_ = os.Remove(p)
			return nil
		}
		if _, statErr := os.Stat(Path(filepath.FromSlash(rel))); os.IsNotExist(statErr) {
			_ = os.Remove(p)
		}
		return nil
	})
	// 目录可能已空：自底向上回收（非空目录 Remove 会失败，忽略即可）。
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
}
