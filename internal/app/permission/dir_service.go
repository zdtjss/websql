package permission

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/conn"
	"websql/internal/pkg/idgen"
)

// connParentItem 连接归属调整项：父级与同目录顺序，不携带连接配置。
type connParentItem struct {
	Id       string `json:"id"`
	ParentId string `json:"parentId"`
	// SortNo 同目录显示顺序；为空表示只调整目录、不改顺序（兼容旧客户端）
	SortNo *int `json:"sortNo"`
}

// moveConnParent 在同一事务内校验并更新连接父级：目录必须已落库，
// 否则 t_conn.parent_id 悬空，经典视图按目录匹配时看不到该连接。
func moveConnParent(items []*connParentItem) error {
	tx, err := dbaccess.Get().Beginx()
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

	tx, err := dbaccess.Get().Beginx()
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
	defer stmt.Close()
	for _, t := range planeDir {
		id := t.Id
		if id == "" {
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
	err := dbaccess.Get().Select(&cfgList, "select id,name,parent_id from t_conn order by sort_no, id")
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
	dbaccess.Get().Select(&cfgList, "select id,name,parent_id from t_conn order by sort_no, id")
	return cfgList
}
