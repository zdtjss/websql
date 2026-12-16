package permission

import (
	"fmt"
	"log"
	"net/http"
	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/audit"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
)

func SaveTree(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	tree := []*DirTree{}
	if err := jsonutil.UnmarshalJson(r.Body, &tree); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	// 目录树（连接/schema 可见范围）变更影响所有角色的数据权限，必须留痕
	op := audit.OpFromContext(r, "permission", "saveTree", "PERMISSION_CHANGE", "high")
	op.Detail = fmt.Sprintf("目录树节点数=%d", len(expendDirTreeAll(tree)))
	// 写入失败必须回滚并回告：整表重建一旦中途失败，静默提交会清空目录结构
	if err := doTreeInsert(tree); err != nil {
		log.Printf("[SaveTree] 保存目录树失败: %v", err)
		op.Status = "failed"
		op.ErrorMsg = err.Error()
		audit.GetAuditService().RecordOp(op)
		response.WriteErr(w, 200, 500, "保存目录树失败，请检查管理库是否已执行最新迁移")
		return
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(w, "")
}

func DelTreeNode(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	nodeID := httpx.PostForm(r, "id")
	op := audit.OpFromContext(r, "permission", "delTreeNode", "PERMISSION_CHANGE", "high")
	op.Detail = "删除目录树节点 id=" + nodeID
	if _, err := dbaccess.Get().Exec("delete from t_tree where id = ?", nodeID); err != nil {
		op.Status = "failed"
		op.ErrorMsg = err.Error()
	} else if nodeID != "" {
		// 目录删除后把其下连接回收为「未指定」：否则 t_conn.parent_id 悬空，
		// 经典视图按 parent_id 精确匹配会把这些连接隐藏起来。
		if _, err := dbaccess.Get().Exec("update t_conn set parent_id = '' where parent_id = ?", nodeID); err != nil {
			op.Status = "failed"
			op.ErrorMsg = err.Error()
		}
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(w, "")
}

// SaveConnParent 批量调整连接所属目录（连接管理页拖动连接节点后保存）。
// 与 SaveConn 的区别：这里只改 t_conn.parent_id / sort_no，不建链校验也不重建连接池——
// 拖动只是改归属与顺序，不应因为目标库暂时离线而无法调整。
func SaveConnParent(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	items := []*connParentItem{}
	if err := jsonutil.UnmarshalJson(r.Body, &items); err != nil {
		response.WriteErr(w, 200, 400, "请求参数解析失败")
		return
	}
	// 连接归属目录决定角色可见范围，属于权限变更，必须留痕
	op := audit.OpFromContext(r, "permission", "saveConnParent", "PERMISSION_CHANGE", "high")
	op.Detail = fmt.Sprintf("调整连接所属目录 %d 个", len(items))
	if err := moveConnParent(items); err != nil {
		op.Status = "failed"
		op.ErrorMsg = err.Error()
		audit.GetAuditService().RecordOp(op)
		response.WriteErr(w, 200, 500, err.Error())
		return
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(w, "")
}

func ListDirTree(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	treeList := []*DirTree{}
	err := dbaccess.Get().Select(&treeList, "select * from t_tree order by sort_no, id")
	if err != nil {
		log.Printf("[ListDirTree] 查询目录树失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	tree := []*conn.Tree{}
	for _, cfg := range treeList {
		tree = append(tree, &conn.Tree{Label: cfg.Label, Parent: cfg.Parent, Id: cfg.Id, Type: conn.TREE_NODE_TYPE_DIR})
	}
	firstLevel := []*conn.Tree{}
	for _, cfg := range tree {
		if cfg.Parent == "" {
			firstLevel = append(firstLevel, cfg)
		}
	}
	for _, cfg := range firstLevel {
		cfg.Children = findChild(cfg, tree, map[string][]*conn.ConnCfgBase{})
	}
	response.WriteOK(w, firstLevel)
}

func ConnBaseTree(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}

	treeList := []*DirTree{}
	err := dbaccess.Get().Select(&treeList, "select * from t_tree order by sort_no, id")
	if err != nil {
		log.Printf("[ConnBaseTree] 查询目录树失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	tree := []*conn.Tree{}
	for _, cfg := range treeList {
		tree = append(tree, &conn.Tree{Label: cfg.Label, Parent: cfg.Parent, Id: cfg.Id, Type: conn.TREE_NODE_TYPE_DIR})
	}
	firstLevel := []*conn.Tree{}
	for _, cfg := range tree {
		if cfg.Parent == "" {
			firstLevel = append(firstLevel, cfg)
		}
	}
	connMap := listConnBase()
	for _, cfg := range firstLevel {
		cfg.Children = append(cfg.Children, findChild(cfg, tree, connMap)...)
	}
	firstLevelConns := []*conn.ConnCfgBase{}
	err = dbaccess.Get().Select(&firstLevelConns, "select id,name,parent_id from t_conn where (parent_id = '' or parent_id is null or parent_id not in (select id from t_tree)) order by sort_no, id")
	if err != nil {
		log.Printf("[ConnBaseTree] 查询一级连接失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}
	for _, c := range firstLevelConns {
		name := ""
		if c.Name != nil {
			name = *c.Name
		}
		firstLevel = append(firstLevel, &conn.Tree{Label: name, Parent: c.ParentId.String(), Id: c.Id, Type: conn.TREE_NODE_TYPE_CONN})
	}
	response.WriteOK(w, firstLevel)
}
