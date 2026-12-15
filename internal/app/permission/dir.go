package permission

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/audit"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

func SaveTree(c *gin.Context) {
	if !admin.CheckAdminPower(c) {
		return
	}
	tree := []*DirTree{}
	if err := jsonutil.UnmarshalJson(c.Request.Body, &tree); err != nil {
		response.WriteErr(c, 200, 400, "请求参数解析失败")
		return
	}
	// 目录树（连接/schema 可见范围）变更影响所有角色的数据权限，必须留痕
	op := audit.OpFromContext(c, "permission", "saveTree", "PERMISSION_CHANGE", "high")
	op.Detail = fmt.Sprintf("目录树节点数=%d", len(expendDirTreeAll(tree)))
	// 写入失败必须回滚并回告：整表重建一旦中途失败，静默提交会清空目录结构
	if err := doTreeInsert(tree); err != nil {
		log.Printf("[SaveTree] 保存目录树失败: %v", err)
		op.Status = "failed"
		op.ErrorMsg = err.Error()
		audit.GetAuditService().RecordOp(op)
		response.WriteErr(c, 200, 500, "保存目录树失败，请检查管理库是否已执行最新迁移")
		return
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(c, "")
}

func DelTreeNode(c *gin.Context) {
	if !admin.CheckAdminPower(c) {
		return
	}
	nodeID := c.PostForm("id")
	op := audit.OpFromContext(c, "permission", "delTreeNode", "PERMISSION_CHANGE", "high")
	op.Detail = "删除目录树节点 id=" + nodeID
	if _, err := getDB().Exec("delete from t_tree where id = ?", nodeID); err != nil {
		op.Status = "failed"
		op.ErrorMsg = err.Error()
	} else if nodeID != "" {
		// 目录删除后把其下连接回收为「未指定」：否则 t_conn.parent_id 悬空，
		// 经典视图按 parent_id 精确匹配会把这些连接隐藏起来。
		if _, err := getDB().Exec("update t_conn set parent_id = '' where parent_id = ?", nodeID); err != nil {
			op.Status = "failed"
			op.ErrorMsg = err.Error()
		}
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(c, "")
}

// connParentItem 连接归属调整项：父级与同目录顺序，不携带连接配置。
type connParentItem struct {
	Id       string `json:"id"`
	ParentId string `json:"parentId"`
	// SortNo 同目录显示顺序；为空表示只调整目录、不改顺序（兼容旧客户端）
	SortNo *int `json:"sortNo"`
}

// SaveConnParent 批量调整连接所属目录（连接管理页拖动连接节点后保存）。
// 与 SaveConn 的区别：这里只改 t_conn.parent_id / sort_no，不建链校验也不重建连接池——
// 拖动只是改归属与顺序，不应因为目标库暂时离线而无法调整。
func SaveConnParent(c *gin.Context) {
	if !admin.CheckAdminPower(c) {
		return
	}
	items := []*connParentItem{}
	if err := jsonutil.UnmarshalJson(c.Request.Body, &items); err != nil {
		response.WriteErr(c, 200, 400, "请求参数解析失败")
		return
	}
	// 连接归属目录决定角色可见范围，属于权限变更，必须留痕
	op := audit.OpFromContext(c, "permission", "saveConnParent", "PERMISSION_CHANGE", "high")
	op.Detail = fmt.Sprintf("调整连接所属目录 %d 个", len(items))
	if err := moveConnParent(items); err != nil {
		op.Status = "failed"
		op.ErrorMsg = err.Error()
		audit.GetAuditService().RecordOp(op)
		response.WriteErr(c, 200, 500, err.Error())
		return
	}
	audit.GetAuditService().RecordOp(op)
	response.WriteOK(c, "")
}

// moveConnParent 在同一事务内校验并更新连接父级：目录必须已落库，
// 否则 t_conn.parent_id 悬空，经典视图按目录匹配时看不到该连接。
func moveConnParent(items []*connParentItem) error {
	tx, err := getDB().Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, it := range items {
		connID := strings.TrimSpace(it.Id)
		if connID == "" {
			continue
		}
		parentID := strings.TrimSpace(it.ParentId)
		if parentID != "" {
			dirCount := 0
			if err := tx.Get(&dirCount, "select count(1) from t_tree where id = ?", parentID); err != nil {
				return err
			}
			if dirCount == 0 {
				return errors.New("目标目录不存在，请先保存目录结构")
			}
		}
		name := ""
		switch err := tx.Get(&name, "select coalesce(name, '') from t_conn where id = ?", connID); {
		case errors.Is(err, sql.ErrNoRows):
			// 连接已被他人删除：跳过，不让整批调整失败
			continue
		case err != nil:
			return err
		}
		// 同目录同名连接无法在树与权限树中区分，与 SaveConn 的约束保持一致
		name = strings.TrimSpace(name)
		if parentID != "" && name != "" {
			dup := 0
			if err := tx.Get(&dup, "select count(1) from t_conn where id <> ? and trim(name) = ? and coalesce(parent_id, '') = ?", connID, name, parentID); err != nil {
				return err
			}
			if dup > 0 {
				return fmt.Errorf("目标目录下已存在同名连接「%s」，请先重命名", name)
			}
		}
		var updateErr error
		if it.SortNo != nil && *it.SortNo >= 0 {
			// 同目录顺序：拖动排序结果；未传时保持原值（只改归属的旧请求）
			_, updateErr = tx.Exec("update t_conn set parent_id = ?, sort_no = ? where id = ?", parentID, *it.SortNo, connID)
		} else {
			_, updateErr = tx.Exec("update t_conn set parent_id = ? where id = ?", parentID, connID)
		}
		if updateErr != nil {
			return updateErr
		}
	}
	return tx.Commit()
}

func ListDirTree(c *gin.Context) {
	if !admin.CheckAdminPower(c) {
		return
	}
	treeList := []*DirTree{}
	err := getDB().Select(&treeList, "select * from t_tree order by sort_no, id")
	if err != nil {
		log.Printf("[ListDirTree] 查询目录树失败: %v", err)
		response.WriteErr(c, 200, 500, "操作失败")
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
	response.WriteOK(c, firstLevel)
}

func ConnBaseTree(c *gin.Context) {
	if !admin.CheckAdminPower(c) {
		return
	}

	treeList := []*DirTree{}
	err := getDB().Select(&treeList, "select * from t_tree order by sort_no, id")
	if err != nil {
		log.Printf("[ConnBaseTree] 查询目录树失败: %v", err)
		response.WriteErr(c, 200, 500, "操作失败")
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
	err = getDB().Select(&firstLevelConns, "select id,name,parent_id from t_conn where (parent_id = '' or parent_id is null or parent_id not in (select id from t_tree)) order by sort_no, id")
	if err != nil {
		log.Printf("[ConnBaseTree] 查询一级连接失败: %v", err)
		response.WriteErr(c, 200, 500, "操作失败")
		return
	}
	for _, c := range firstLevelConns {
		name := ""
		if c.Name != nil {
			name = *c.Name
		}
		firstLevel = append(firstLevel, &conn.Tree{Label: name, Parent: c.ParentId.String(), Id: c.Id, Type: conn.TREE_NODE_TYPE_CONN})
	}
	response.WriteOK(c, firstLevel)
}

func findChild(curNode *conn.Tree, nodes []*conn.Tree, connMap map[string][]*conn.ConnCfgBase) []*conn.Tree {
	childConn := make([]*conn.Tree, 0)
	conns, ok := connMap[curNode.Id]
	if ok {
		for _, c := range conns {
			name := ""
			if c.Name != nil {
				name = *c.Name
			}
			childConn = append(childConn, &conn.Tree{Label: name, Parent: c.ParentId.String(), Id: c.Id, Type: conn.TREE_NODE_TYPE_CONN})
		}
	}
	curNode.Children = append(curNode.Children, childConn...)
	child := make([]*conn.Tree, 0)
	for _, cfg := range nodes {
		if cfg.Parent == curNode.Id {
			child = append(child, cfg)
			cfg.Children = append(cfg.Children, findChild(cfg, nodes, connMap)...)
		}
	}
	return child
}

// doTreeInsert 按提交顺序整表重建目录树，同级顺序写入 sort_no。
// 任一节点写入失败即返回错误（由调用方回滚），避免只删不插把目录树清空。
func doTreeInsert(tree []*DirTree) error {
	planeDir := expendDirTreeAll(tree)

	tx, err := getDB().Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("delete from t_tree"); err != nil {
		return err
	}

	stmt, err := tx.Prepare("insert into t_tree (id, label, parent, sort_no) values (?, ?, ?, ?)")
	if err != nil {
		return err
	}
	for _, t := range planeDir {
		id := t.Id
		if id == "" {
			time.Sleep(3 * time.Millisecond)
			id = idgen.RandomStr()
		}
		if _, err := stmt.Exec(id, &t.Label, &t.Parent, t.SortNo); err != nil {
			return fmt.Errorf("写入目录节点 %s 失败: %w", id, err)
		}
	}
	return tx.Commit()
}

// expendDirTreeAll 摊平整棵目录树，并按同级数组下标写入 sort_no：
// 前端拖动后的顺序就是提交数组的顺序，无需额外的排序列参数。
func expendDirTreeAll(root []*DirTree) []*DirTree {
	all := []*DirTree{}
	for i, t := range root {
		t.SortNo = i
		all = append(all, t)
		all = append(all, expendDirTree(t)...)
	}
	return all
}

func expendDirTree(p *DirTree) []*DirTree {
	child := []*DirTree{}
	for i, t := range p.Children {
		t.Parent = p.Id
		t.SortNo = i
		child = append(child, t)
		if t.Children != nil {
			child = append(child, expendDirTree(t)...)
		}
	}
	return child
}

func listConnBase() map[string][]*conn.ConnCfgBase {
	cfgList := []*conn.ConnCfgBase{}
	// 同目录内按拖动排序结果输出（未选的列也可用于 order by）
	err := getDB().Select(&cfgList, "select id,name,parent_id from t_conn order by sort_no, id")
	if err != nil {
		log.Printf("[listConnBase] 查询连接基础列表失败: %v", err)
		return nil
	}
	rolePowerMap := make(map[string][]*conn.ConnCfgBase, len(cfgList))
	for _, c := range cfgList {
		pid := c.ParentId.String()
		v, ok := rolePowerMap[pid]
		if !ok {
			v = []*conn.ConnCfgBase{}
		}
		v = append(v, c)
		rolePowerMap[pid] = v
	}
	return rolePowerMap
}

func ListConnBaseFromDB() []*conn.ConnCfgBase {
	cfgList := []*conn.ConnCfgBase{}
	getDB().Select(&cfgList, "select id,name,parent_id from t_conn order by sort_no, id")
	return cfgList
}