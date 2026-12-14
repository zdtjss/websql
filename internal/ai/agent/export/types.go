package export

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"websql/internal/ai/agent/sqlutil"
	database "websql/internal/database"

	"github.com/jmoiron/sqlx"
)

type QueryResult struct {
	Columns []string
	Data    []map[string]any
}

// QueryRunner 由调用方（agent 层）注入，用于在导出取数前完成权限校验与结果脱敏。
//
// 导出包不依赖权限模型：Agent 链路必须注入 Runner；未注入时直接 fail-closed，
// 不能退化为直查（否则 Excel 等原生导出会绕过列级权限与脱敏）。
type QueryRunner interface {
	QueryForExport(ctx context.Context, sql string, maxRows int) (*QueryResult, error)
}

// firstQueryRunner 取第一个非空 Runner（兼容旧构造函数的可变参数形式）。
func firstQueryRunner(runners []QueryRunner) QueryRunner {
	for _, runner := range runners {
		if runner != nil {
			return runner
		}
	}
	return nil
}

// runExportQuery 统一取数入口：必须经权限校验执行器，缺少 Runner 一律拒绝。
func runExportQuery(ctx context.Context, conn *sqlx.DB, runner QueryRunner, sql string) (*QueryResult, error) {
	if runner == nil {
		return nil, fmt.Errorf("导出取数缺少权限执行器，已拒绝：请通过 Agent 导出链路执行")
	}
	return runner.QueryForExport(ctx, sql, maxExportRows)
}

// maxExportRows 导出工具的行数硬上限（读取上限 + 1 行用于判定是否超限）。
// 导出无行数上限时，一条 `SELECT * FROM 大表` 会把整表读进内存并写盘，
// 既可能 OOM 也会生成超大文件，因此超过上限直接拒绝并提示模型先聚合/过滤。
const maxExportRows = 100_000

func QueryForExport(conn *sqlx.DB, sql string) (*QueryResult, error) {
	qr, truncated, err := queryForExport(conn, sql, maxExportRows)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, fmt.Errorf("导出数据量超过上限（%d 行）。请先用聚合（GROUP BY/COUNT）或 WHERE 条件缩小范围，或分批导出", maxExportRows)
	}
	return qr, nil
}

// QueryForExportLimit 执行只读导出查询，最多返回 limit 行（超出部分静默截断）。
// 用于报告内嵌数据绑定（明细表/图表）等只展示前 N 行的场景。
func QueryForExportLimit(conn *sqlx.DB, sql string, limit int) (*QueryResult, error) {
	if limit <= 0 || limit > maxExportRows {
		limit = maxExportRows
	}
	qr, _, err := queryForExport(conn, sql, limit)
	return qr, err
}

// queryForExport 执行导出查询并读取至多 limit 行；truncated 表示结果超出 limit 被截断。
func queryForExport(conn *sqlx.DB, sql string, limit int) (qr *QueryResult, truncated bool, err error) {
	if conn == nil {
		return nil, false, errors.New("数据库连接不可用，无法执行导出查询")
	}
	sql = strings.TrimSpace(sql)
	if sql == "" {
		return nil, false, errors.New("SQL 不能为空")
	}
	stripped := sqlutil.StripSQLComments(sql)
	upper := strings.ToUpper(stripped)
	if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "WITH") {
		return nil, false, errors.New("导出仅支持 SELECT 查询")
	}
	if strings.HasPrefix(upper, "WITH") {
		// 词级扫描写关键字：可识别被 CTE 包裹的写操作，且不受空白字符变体（制表符/换行）影响
		if sqlutil.HasWriteKeyword(sql) {
			return nil, false, errors.New("导出查询不允许包含写操作")
		}
	}

	rows, err := conn.Queryx(sql)
	if err != nil {
		return nil, false, fmt.Errorf("查询失败：%w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, false, fmt.Errorf("获取列信息失败：%w", err)
	}

	data, err := database.GetResultRowsForExport(conn.DriverName(), rows, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("获取查询结果失败：%w", err)
	}
	if len(data) > limit {
		data = data[:limit]
		truncated = true
	}
	return &QueryResult{Columns: cols, Data: data}, truncated, nil
}

// SanitizeFileName 生成安全的导出文件名（不含扩展名）。
//
// 安全要求：模型/用户可控的 fileName 必须被限制为「纯文件名」，禁止任何目录成分，
// 否则 `../../x` 之类的输入会导致导出的写盘操作逃逸出 exports 目录（任意文件写入）。
// 处理步骤：
//  1. 剥离已知扩展名
//  2. 用 filepath.Base 去掉目录部分（Unix/Windows 分隔符均处理）
//  3. 逐字符剔除路径分隔符、盘符冒号、控制字符
//  4. 去掉首尾空白与点，防止 "." / ".." / 隐藏文件
//  5. 兜底为 defaultPrefix，并限制长度
//  6. 追加「时间戳 + 随机后缀」形成不可枚举的能力 URL（下载侧另有归属校验兜底）
func SanitizeFileName(name, defaultPrefix string) string {
	timestamp := time.Now().Format("20060102_150405")
	for _, ext := range []string{".xlsx", ".xls", ".csv", ".docx", ".pptx", ".png", ".jpg", ".html"} {
		name = strings.TrimSuffix(name, ext)
	}
	// 先按两种分隔符取最后一段，兼容跨平台（filepath.Base 在 Linux 不识别 "\"）
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		name = defaultPrefix
	}
	if runes := []rune(name); len(runes) > 80 {
		name = string(runes[:80])
	}
	return fmt.Sprintf("%s_%s_%s", name, timestamp, randomToken4())
}

// randomToken4 返回 8 位十六进制随机串（32bit），使导出 URL 不可枚举。
func randomToken4() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano()&0xFFFFFFFF, 16)
	}
	return hex.EncodeToString(b)
}

// 导出根目录：默认 ./exports，可由配置 export.dir 覆盖。
// 所有落盘、元数据、归属记录、沙箱运行目录都必须经 Root/Path，
// 避免依赖进程 CWD 导致“导出成功但下载 404 / 修复找不到文件”。
var exportRootState struct {
	mu  sync.RWMutex
	dir string
}

// SetRoot 设置导出根目录（绝对路径）并初始化目录。
//
// 导出根变更必须同时失效 .meta 索引，否则旧快照会被当作当前目录的索引使用。
func SetRoot(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		dir = "exports"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	exportRootState.mu.Lock()
	exportRootState.dir = abs
	exportRootState.mu.Unlock()
	invalidateArtifactMetaIndex()
	EnsureExportsDir()
}

// rootLocked 返回导出根（调用方持 RLock）。
func rootLocked() string {
	if exportRootState.dir != "" {
		return exportRootState.dir
	}
	if abs, err := filepath.Abs("exports"); err == nil {
		return abs
	}
	return "exports"
}

// Root 返回导出根目录绝对路径。
func Root() string {
	exportRootState.mu.RLock()
	defer exportRootState.mu.RUnlock()
	return rootLocked()
}

// artifactsDir 返回导出元数据目录（随导出根变化）。
func artifactsDir() string {
	exportRootState.mu.RLock()
	defer exportRootState.mu.RUnlock()
	return filepath.Join(rootLocked(), ".meta")
}

// ownersDir 返回导出归属登记目录（随导出根变化）。
func ownersDir() string {
	exportRootState.mu.RLock()
	defer exportRootState.mu.RUnlock()
	return filepath.Join(rootLocked(), ".owners")
}

// Path 在导出根目录下拼接路径。
func Path(elem ...string) string {
	parts := make([]string, 0, len(elem)+1)
	parts = append(parts, Root())
	parts = append(parts, elem...)
	return filepath.Join(parts...)
}

func EnsureExportsDir() {
	_ = os.MkdirAll(Root(), 0755)
}

// exportDateLayout 导出归档的日期目录格式（按天）。
const exportDateLayout = "20060102"

// userExportRelDir 返回用户当天的导出相对目录：users/<用户段>/<YYYYMMDD>。
// 用户段与沙箱一致（SandboxUserSegment），无用户上下文归入 _anon。
func userExportRelDir(userID string) string {
	return filepath.Join("users", SandboxUserSegment(userID), time.Now().Format(exportDateLayout))
}

// userExportRelPath 返回用户当天导出文件的相对路径（相对导出根）。
func userExportRelPath(userID, fileName string) string {
	return filepath.Join(userExportRelDir(userID), fileName)
}

// exportsDirAbs 返回导出目录的绝对路径（供子进程环境变量 WEBSQL_EXPORT_DIR 使用）。
func exportsDirAbs() string { return Root() }

func ColIndex(cols []string, name string) int {
	for i, c := range cols {
		if c == name {
			return i
		}
	}
	return -1
}

func ToFloat64(v any) (float64, error) {
	switch val := v.(type) {
	case float64:
		return val, nil
	case float32:
		return float64(val), nil
	case int:
		return float64(val), nil
	case int64:
		return float64(val), nil
	case int32:
		return float64(val), nil
	case string:
		return strconv.ParseFloat(val, 64)
	case []byte:
		return strconv.ParseFloat(string(val), 64)
	default:
		s := fmt.Sprintf("%v", v)
		return strconv.ParseFloat(s, 64)
	}
}

func DetectNumericCols(qr *QueryResult) []string {
	if len(qr.Data) == 0 {
		return nil
	}
	var numeric []string
	for _, col := range qr.Columns {
		if _, err := ToFloat64(qr.Data[0][col]); err == nil {
			numeric = append(numeric, col)
		}
	}
	return numeric
}

func CalcNumericStats(qr *QueryResult, col string) (min, max, avg float64, count int) {
	min = 1e18
	max = -1e18
	var sum float64
	for _, row := range qr.Data {
		if v, err := ToFloat64(row[col]); err == nil {
			sum += v
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
			count++
		}
	}
	if count > 0 {
		avg = sum / float64(count)
	}
	return
}

func FindFieldIndex(columns []string, field string) int {
	idx := ColIndex(columns, field)
	if idx >= 0 {
		return idx
	}
	lower := strings.ToLower(field)
	for i, c := range columns {
		if strings.Contains(strings.ToLower(c), lower) {
			return i
		}
	}
	return -1
}

type ExcelChartSeriesDef struct {
	YAxisField string `json:"yAxisField" jsonschema:"required" jsonschema_description:"Y 轴字段名"`
	Name       string `json:"name" jsonschema_description:"系列名称，用于图例显示"`
}

type ExcelChart struct {
	ChartType  string                `json:"chartType" jsonschema:"required" jsonschema_description:"图表类型: line, bar, pie, area, scatter, radar, stackedBar, doughnut"`
	XAxisField string                `json:"xAxisField" jsonschema:"required" jsonschema_description:"X 轴字段名（须与查询结果列名一致）"`
	Series     []ExcelChartSeriesDef `json:"series" jsonschema:"required" jsonschema_description:"Y 轴系列，可指定多个字段生成多系列图表"`
	ChartTitle string                `json:"chartTitle" jsonschema_description:"图表标题"`
}

type ExportExcelInput struct {
	SQL      string `json:"sql" jsonschema:"required" jsonschema_description:"用于导出的 SELECT SQL"`
	FileName string `json:"fileName" jsonschema_description:"文件名（不含扩展名）"`
	Title    string `json:"title" jsonschema_description:"表格标题（可选）"`
}

type ExportExcelOutput struct {
	Message     string `json:"message"`
	RowCount    int    `json:"rowCount"`
	DownloadURL string `json:"downloadUrl"`
	FileType    string `json:"fileType"`
	Version     int    `json:"version,omitempty"`
}

type ExportExcelWithChartInput struct {
	SQL        string       `json:"sql" jsonschema:"required" jsonschema_description:"用于导出的 SELECT SQL"`
	FileName   string       `json:"fileName" jsonschema_description:"文件名（不含扩展名）"`
	Charts     []ExcelChart `json:"charts" jsonschema_description:"图表定义列表，每个元素在「图表」工作表生成一个原生可编辑图表。支持多条折线/柱状（通过 series 指定多个 Y 字段）"`
	ChartType  string       `json:"chartType" jsonschema_description:"单图兼容字段（建议改用 charts）：图表类型 bar/line/pie/area/scatter/radar 等"`
	XAxisField string       `json:"xAxisField" jsonschema_description:"单图兼容字段（建议改用 charts）：X 轴字段名"`
	YAxisField string       `json:"yAxisField" jsonschema_description:"单图兼容字段（建议改用 charts）：Y 轴字段名"`
	ChartTitle string       `json:"chartTitle" jsonschema_description:"图表标题（可选）"`
	Summary    string       `json:"summary" jsonschema_description:"分析摘要/结论与建议（扩展 Markdown，可选）：渲染到「分析摘要」工作表，支持标题/段落/列表/kpi/table；建议写 3~5 条结论与建议，使 Excel 也能直接汇报。图表请用 charts 参数"`
}

type ExportExcelWithChartOutput struct {
	Message     string `json:"message"`
	RowCount    int    `json:"rowCount"`
	ChartCount  int    `json:"chartCount"`
	DownloadURL string `json:"downloadUrl"`
	FileType    string `json:"fileType"`
	Version     int    `json:"version,omitempty"`
}

// ExportReportInput 报告类导出统一入参（export_analysis_docx / export_ppt / export_html 共用）。
//
// 两种模式：
//   - content 模式（推荐）：直接传扩展 Markdown 正文，支持 ```kpi 指标卡、
//     ```chart 图表（可给 categories/series，也可给 sql 由服务端经权限校验取数）、
//     ```table 数据表、> [!NOTE] 提示框、$$公式$$、<!-- pagebreak --> 分页；
//     正文应达到「可直接对外汇报」的结构：章节标题 + 指标卡 + 图表 + 关键明细 + 结论与建议；
//   - sql 模式：仅给 SQL 时服务端自动生成「指标卡 + 图表 + 明细表」图文报告。
type ExportReportInput struct {
	Title    string `json:"title" jsonschema_description:"报告标题（显示在封面，报告级导出必填）"`
	Subtitle string `json:"subtitle" jsonschema_description:"副标题（建议写统计口径、时间范围、数据来源）"`
	Theme    string `json:"theme" jsonschema_description:"视觉主题：business(默认，商务蓝) | tech(深色科技风)；全篇统一一个主题"`
	Content  string `json:"content" jsonschema_description:"报告正文（扩展 Markdown，与 sql 二选一，推荐）。须含章节标题、kpi 指标卡、至少一个 chart 图表、必要 table 明细、结论与建议；支持标题/段落/列表/表格/引用/kpi/chart/table/mermaid/公式/分页"`
	FileName string `json:"fileName" jsonschema_description:"文件名（不含扩展名）"`
	SQL      string `json:"sql" jsonschema_description:"SELECT SQL（与 content 二选一；仅提供 SQL 时自动生成指标卡/图表/明细表，仍建议用 content 补充结论）"`
}

type ExportReportOutput struct {
	Message      string `json:"message"`
	SlideCount   int    `json:"slideCount,omitempty"`
	SectionCount int    `json:"sectionCount,omitempty"`
	ChartCount   int    `json:"chartCount,omitempty"`
	TableCount   int    `json:"tableCount,omitempty"`
	DownloadURL  string `json:"downloadUrl"`
	FileType     string `json:"fileType"`
	Version      int    `json:"version,omitempty"`
}
