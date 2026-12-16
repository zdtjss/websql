package backup

import (
	"net/http"

	"websql/internal/audit"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
)

func CreateBackup(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	schema := httpx.PostForm(r, "schema")
	name := httpx.PostForm(r, "name")
	description := httpx.PostForm(r, "description")
	tablesStr := httpx.PostForm(r, "tables")
	withData := httpx.DefaultPostForm(r, "withData", "true")
	encrypt := httpx.DefaultPostForm(r, "encrypt", "false")
	_ = httpx.DefaultPostForm(r, "compress", "false")
	authorization := appctx.GetAuthorization(r)

	// 异步执行备份，立即返回 taskId 供前端轮询进度
	taskId := getDefaultBackup().CreateBackupAsync(connId, schema, name, description, tablesStr, withData, encrypt, authorization)
	response.WriteOK(w, map[string]any{
		"taskId": taskId,
		"status": "running",
	})
}

// GetBackupProgress 查询备份任务进度，对应 GET /backup/progress
func GetBackupProgress(w http.ResponseWriter, r *http.Request) {
	taskId := httpx.Query(r, "taskId")

	progress, ok := FetchBackupProgress(taskId)
	if !ok {
		// 进度不存在（已被清理或 taskId 非法），返回 not_found 状态
		response.WriteOK(w, map[string]any{
			"status":  "not_found",
			"message": "进度信息不存在或已过期",
		})
		return
	}
	response.WriteOK(w, progress)
}

func ListBackups(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")

	result, err := getDefaultBackup().ListBackups(connId, schema)
	if err != nil {
		response.WriteErr(w, http.StatusOK, 500, err.Error())
		return
	}
	response.WriteOK(w, result)
}

func RestoreBackup(w http.ResponseWriter, r *http.Request) {
	backupId := httpx.PostForm(r, "backupId")
	connId := appctx.GetConnID(r)
	authorization := appctx.GetAuthorization(r)

	// 备份恢复会整表/整库回写数据，属高危操作，必须留痕（成功与失败都记录）
	op := audit.OpFromContext(r, "backup", "restore", "RESTORE", "high")
	op.ConnID = connId
	op.Detail = "backupId=" + backupId

	result, err := getDefaultBackup().RestoreBackup(backupId, connId, authorization)
	if err != nil {
		op.Status = "failed"
		op.ErrorMsg = err.Error()
		audit.GetAuditService().RecordOp(op)
		response.WriteErr(w, http.StatusOK, 400, err.Error())
		return
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(w, result)
}

func DeleteBackup(w http.ResponseWriter, r *http.Request) {
	backupId := httpx.PostForm(r, "backupId")

	err := getDefaultBackup().DeleteBackup(backupId)
	if err != nil {
		response.WriteErr(w, http.StatusOK, 500, err.Error())
		return
	}
	response.WriteOK(w, map[string]any{"success": true})
}

func GetBackupTables(w http.ResponseWriter, r *http.Request) {
	connId := appctx.GetConnID(r)
	schema := httpx.Query(r, "schema")
	authorization := appctx.GetAuthorization(r)

	result, err := getDefaultBackup().GetBackupTables(connId, schema, authorization)
	if err != nil {
		response.WriteErr(w, http.StatusOK, 500, err.Error())
		return
	}
	response.WriteOK(w, result)
}

func DownloadBackup(w http.ResponseWriter, r *http.Request) {
	backupId := httpx.Query(r, "backupId")

	err := getDefaultBackup().DownloadBackup(w, r, backupId)
	if err != nil {
		response.WriteErr(w, http.StatusNotFound, 500, err.Error())
		return
	}
}
