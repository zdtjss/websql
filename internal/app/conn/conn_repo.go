package conn

import (
	"bytes"
	"database/sql"
	"log"
	"strings"

	"websql/internal/app/admin"
	"websql/internal/pkg/crypto"
	"websql/internal/pkg/idgen"

	"github.com/jmoiron/sqlx"
)

// ConnRepo 定义连接配置数据访问接口，所有针对 t_conn 的 SQL 查询均在此实现
type ConnRepo interface {
	InsertConn(cfg *ConnCfg, dbSchema, dbVersion string) (string, error)
	UpdateConn(cfg *ConnCfg, dbSchema, dbVersion string) error
	UpdateConnWithPwd(cfg *ConnCfg, dbSchema, dbVersion string) error
	CountConnByName(name, parentId, excludeId string) (int, error)
	CountDirById(id string) (int, error)
	FindConnByIdWithParent(id string) ([]ConnCfg, error)
	DeleteConn(id string) error
	FindConnList(parentId string, userPower *admin.UserPower) ([]ConnCfg, error)
	FindConnList2(name, parentId string, pageSize, offset int) ([]ConnCfg, int, error)
	FindConnBaseList() ([]*ConnCfgBase, error)
	FindUserConnList(userPower *admin.UserPower) ([]UserConnDTO, error)
	FindConnById(id string) ([]ConnCfg, error)
}

type connRepo struct {
	db *sqlx.DB
}

// NewConnRepo 创建 ConnRepo 实例，接受 *sqlx.DB 以便未来依赖注入
func NewConnRepo(db *sqlx.DB) ConnRepo {
	return &connRepo{db: db}
}

// CountConnByName 统计同目录下的同名连接数；excludeId 非空时排除自身（编辑场景）。
func (r *connRepo) CountConnByName(name, parentId, excludeId string) (int, error) {
	var count int
	query := "select count(*) from t_conn where trim(name) = ? and coalesce(parent_id, '') = ?"
	args := []any{strings.TrimSpace(name), parentId}
	if excludeId != "" {
		query += " and id <> ?"
		args = append(args, excludeId)
	}
	err := r.db.Get(&count, query, args...)
	return count, err
}

// CountDirById 统计目录树中指定节点数量，用于保存连接时校验所属目录已落库。
func (r *connRepo) CountDirById(id string) (int, error) {
	var count int
	err := r.db.Get(&count, "select count(*) from t_tree where id = ?", id)
	return count, err
}

func (r *connRepo) InsertConn(cfg *ConnCfg, dbSchema, dbVersion string) (string, error) {
	savedId := idgen.RandomStr()
	stmt, _ := r.db.Prepare("insert into t_conn (id, name, db_type, parent_id, user, pwd, url, db_schema, db_version, sort_no) values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
	pwdEncoded := ""
	if cfg.Pwd != nil && *cfg.Pwd != "" {
		encoded, encErr := crypto.AESEncode(*cfg.Pwd)
		if encErr != nil {
			return "", encErr
		}
		pwdEncoded = encoded
	}
	// 新连接排到同目录末尾，与连接管理页「新增即追加」的表现一致
	_, err := stmt.Exec(savedId, cfg.Name, cfg.DbType, cfg.ParentId.String(), cfg.User, pwdEncoded, cfg.Url, dbSchema, dbVersion, r.nextSortNo(cfg.ParentId.String()))
	if err != nil {
		return "", err
	}
	return savedId, nil
}

// nextSortNo 返回指定目录下一个可用的排序号（空目录返回 0）。
// 并发新增可能取到相同值，读取侧再按 id 兜底排序，不会出现顺序错乱。
func (r *connRepo) nextSortNo(parentId string) int {
	maxSort := sql.NullInt64{}
	if err := r.db.Get(&maxSort, "select max(sort_no) from t_conn where coalesce(parent_id, '') = ?", parentId); err != nil {
		log.Printf("[nextSortNo] 查询目录内最大排序号失败: %v", err)
		return 0
	}
	if maxSort.Valid {
		return int(maxSort.Int64) + 1
	}
	return 0
}

func (r *connRepo) UpdateConn(cfg *ConnCfg, dbSchema, dbVersion string) error {
	stmt, _ := r.db.Prepare("update t_conn set name = ?, db_type = ?,parent_id = ?, user = ?, url = ?, db_schema = ?, db_version = ? where id = ?")
	_, err := stmt.Exec(cfg.Name, cfg.DbType, cfg.ParentId.String(), cfg.User, cfg.Url, dbSchema, dbVersion, cfg.Id)
	return err
}

func (r *connRepo) UpdateConnWithPwd(cfg *ConnCfg, dbSchema, dbVersion string) error {
	stmt, _ := r.db.Prepare("update t_conn set name = ?, db_type = ?,parent_id = ?, user = ?, pwd = ?, url = ?, db_schema = ?, db_version = ? where id = ?")
	pwdEncoded, err := crypto.AESEncode(*cfg.Pwd)
	if err != nil {
		return err
	}
	_, err = stmt.Exec(cfg.Name, cfg.DbType, cfg.ParentId.String(), cfg.User, pwdEncoded, cfg.Url, dbSchema, dbVersion, cfg.Id)
	return err
}

func (r *connRepo) FindConnByIdWithParent(id string) ([]ConnCfg, error) {
	saved := []ConnCfg{}
	err := r.db.Select(&saved, "select c.*, t.label parent_name from t_conn c left join t_tree t on c.parent_id = t.id where c.id = ?", id)
	if err != nil {
		log.Printf("[SaveConn] 查询保存结果失败: %v", err)
		return nil, err
	}
	return saved, nil
}

func (r *connRepo) DeleteConn(id string) error {
	_, err := r.db.Exec("delete from t_conn where id = ?", id)
	return err
}

func (r *connRepo) FindConnList(parentId string, userPower *admin.UserPower) ([]ConnCfg, error) {
	if parentId == "" {
		return nil, nil
	}
	param := []any{}
	sql := bytes.Buffer{}
	sql.WriteString("select * from t_conn")
	if strings.EqualFold(parentId, "noneParent") {
		// 父目录未落库/已被删除的连接同样归入「未指定」，与连接管理页、角色权限树保持一致
		sql.WriteString(" where (parent_id = '' or parent_id is null or parent_id not in (select id from t_tree))")
	} else if parentId != "" {
		param = append(param, parentId)
		sql.WriteString(" where parent_id = ?")
	}
	admin.AppendPmsn(&sql, "id", &param, userPower)
	// 连接管理页拖动排序的结果落 sort_no，未保存过顺序时按 id 稳定输出
	sql.WriteString(" order by sort_no, id")
	cfgList := []ConnCfg{}
	err := r.db.Select(&cfgList, sql.String(), param...)
	if err != nil {
		log.Printf("[ListConn] 查询连接列表失败: %v", err)
		return nil, err
	}
	return cfgList, nil
}

func (r *connRepo) FindConnList2(name, parentId string, pageSize, offset int) ([]ConnCfg, int, error) {
	param := []any{}
	sql := bytes.Buffer{}
	sql.WriteString("select c.*,t.label parent_name from t_conn c left join t_tree t on c.parent_id = t.id where 1 = 1 ")
	if name != "" {
		sql.WriteString(" and c.name like ?")
		param = append(param, "%"+name+"%")
	}
	if parentId != "" {
		if parentId == "none" {
			sql.WriteString(" and (c.parent_id = '' or c.parent_id is null)")
		} else {
			sql.WriteString(" and c.parent_id = ?")
			param = append(param, parentId)
		}
	}

	countSQL := "select count(*) from (" + sql.String() + ") as total_count"
	var total int
	err := r.db.Get(&total, countSQL, param...)
	if err != nil {
		log.Printf("[ListConn2] 查询总数失败: %v", err)
		return nil, 0, err
	}

	sql.WriteString(" order by c.sort_no, c.id limit ? offset ?")
	param = append(param, pageSize, offset)

	cfgList := []ConnCfg{}
	err = r.db.Select(&cfgList, sql.String(), param...)
	if err != nil {
		log.Printf("[ListConn2] 查询列表失败: %v", err)
		return nil, 0, err
	}
	return cfgList, total, nil
}

func (r *connRepo) FindConnBaseList() ([]*ConnCfgBase, error) {
	cfgList := []*ConnCfgBase{}
	err := r.db.Select(&cfgList, "select id,name,parent_id from t_conn order by sort_no, id")
	if err != nil {
		log.Printf("[ListConnBase] 查询连接基础列表失败: %v", err)
		return nil, err
	}
	return cfgList, nil
}

// UserConnDTO 用户连接列表数据传输对象
//
// 仅暴露展示所需字段：dbType 供前端解析方言（普通用户无管理员接口 /listConn2 可用），
// 账号、密码、URL 等敏感信息一律不返回。
type UserConnDTO struct {
	ConnId    string  `json:"connId" db:"id"`
	Name      string  `json:"name" db:"name"`
	DbType    string  `json:"dbType" db:"db_type"`
	DbSchema  *string `json:"dbSchema" db:"db_schema"`
	DbVersion *string `json:"dbVersion" db:"db_version"`
	DirName   *string `json:"dirName" db:"dir_name"`
}

func (r *connRepo) FindUserConnList(userPower *admin.UserPower) ([]UserConnDTO, error) {
	dtoList := []UserConnDTO{}
	param := []any{}
	sql := bytes.Buffer{}
	// db_type 在 t_conn 上可为 NULL，脏数据会拖垮整条列表，统一按空串返回。
	sql.WriteString("select c.id, c.name, coalesce(c.db_type, '') as db_type, c.db_schema, c.db_version, t.label as dir_name from t_conn c left join t_tree t on c.parent_id = t.id where 1 = 1 ")
	admin.AppendPmsn(&sql, "c.id", &param, userPower)

	sql.WriteString(" order by t.sort_no, t.label, c.sort_no, c.name ")
	err := r.db.Select(&dtoList, sql.String(), param...)
	if err != nil {
		log.Printf("[ListUserConn] 查询用户连接列表失败: %v", err)
		return nil, err
	}
	return dtoList, nil
}

func (r *connRepo) FindConnById(id string) ([]ConnCfg, error) {
	cfgList := []ConnCfg{}
	err := r.db.Select(&cfgList, "select * from t_conn where id = ?", id)
	return cfgList, err
}
