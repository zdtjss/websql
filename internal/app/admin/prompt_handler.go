package admin

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"

	"github.com/jmoiron/sqlx"
)

func getCurrentUserId(w http.ResponseWriter, r *http.Request) string {
	return appctx.GetUserID(r)
}

func PromptList(w http.ResponseWriter, r *http.Request) {
	userId := getCurrentUserId(w, r)

	tab := strings.TrimSpace(httpx.Query(r, "tab"))
	keyword := strings.TrimSpace(httpx.Query(r, "keyword"))
	page, _ := strconv.Atoi(httpx.DefaultQuery(r, "page", "1"))
	pageSize, _ := strconv.Atoi(httpx.DefaultQuery(r, "pageSize", "0"))
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	offset := (page - 1) * pageSize

	userRoleIds := []string{}
	dbaccess.Get().Select(&userRoleIds, "select role_id from t_user_role where user_id = ?", userId)

	keywordCond := ""
	if keyword != "" {
		keywordCond = " and p.title like ?"
	}

	tabCond := ""
	switch tab {
	case "mine":
		tabCond = " and (t.role_id is null or t.role_id = '')"
	case "system":
		tabCond = " and (t.role_id is not null and t.role_id <> '')"
	}

	var innerSql string
	var countSql string
	var args []any
	var countArgs []any

	if len(userRoleIds) > 0 {
		rolePlaceholders := strings.Repeat("?,", len(userRoleIds))
		rolePlaceholders = rolePlaceholders[:len(rolePlaceholders)-1]
		innerSql = `
			select p.id, p.title, p.content, p.created_by, p.role_id, ` + promptColumnsAlias + `, p.created_at, p.updated_at
			from t_prompt p
			where p.created_by = ?` + keywordCond + `
			union
			select p.id, p.title, p.content, p.created_by, p.role_id, ` + promptColumnsAlias + `, p.created_at, p.updated_at
			from t_prompt p
			inner join t_prompt_share ps on p.id = ps.prompt_id
			where ps.shared_to = ?` + keywordCond + `
			union
			select p.id, p.title, p.content, p.created_by, p.role_id, ` + promptColumnsAlias + `, p.created_at, p.updated_at
			from t_prompt p
			where p.role_id in (` + rolePlaceholders + `)` + keywordCond
		args = []any{userId}
		countArgs = []any{userId}
		if keyword != "" {
			args = append(args, "%"+keyword+"%")
			countArgs = append(countArgs, "%"+keyword+"%")
		}
		args = append(args, userId)
		countArgs = append(countArgs, userId)
		if keyword != "" {
			args = append(args, "%"+keyword+"%")
			countArgs = append(countArgs, "%"+keyword+"%")
		}
		for _, rid := range userRoleIds {
			args = append(args, rid)
			countArgs = append(countArgs, rid)
		}
		if keyword != "" {
			args = append(args, "%"+keyword+"%")
			countArgs = append(countArgs, "%"+keyword+"%")
		}
	} else {
		innerSql = `
			select p.id, p.title, p.content, p.created_by, p.role_id, ` + promptColumnsAlias + `, p.created_at, p.updated_at
			from t_prompt p
			where p.created_by = ?` + keywordCond + `
			union
			select p.id, p.title, p.content, p.created_by, p.role_id, ` + promptColumnsAlias + `, p.created_at, p.updated_at
			from t_prompt p
			inner join t_prompt_share ps on p.id = ps.prompt_id
			where ps.shared_to = ?` + keywordCond
		args = []any{userId}
		countArgs = []any{userId}
		if keyword != "" {
			args = append(args, "%"+keyword+"%")
			countArgs = append(countArgs, "%"+keyword+"%")
		}
		args = append(args, userId)
		countArgs = append(countArgs, userId)
		if keyword != "" {
			args = append(args, "%"+keyword+"%")
			countArgs = append(countArgs, "%"+keyword+"%")
		}
	}

	var countResult int
	countSql = "select count(*) from (" + innerSql + ") t where 1=1" + tabCond
	if err := dbaccess.Get().Get(&countResult, countSql, countArgs...); err != nil {
		log.Printf("查询提示词数量失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	pagedSql := "select * from (" + innerSql + ") t where 1=1" + tabCond +
		" order by updated_at desc limit ? offset ?"
	args = append(args, pageSize, offset)

	prompts := []*Prompt{}
	if err := dbaccess.Get().Select(&prompts, pagedSql, args...); err != nil {
		log.Printf("查询提示词列表失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	if prompts == nil {
		prompts = []*Prompt{}
	}

	for _, p := range prompts {
		p.CurrentUserId = userId
		if p.RoleId != nil && *p.RoleId != "" {
			p.IsRolePrompt = true
			var roleName string
			err := dbaccess.Get().Get(&roleName, "select name from t_role where id = ?", *p.RoleId)
			if err == nil && roleName != "" {
				p.RoleName = roleName
			}
		}
		p.IsShared = p.CreatedBy != nil && *p.CreatedBy != userId
		p.CanEdit = canWritePrompt(p, userId, userRoleIds)
		p.CanDelete = canDeletePrompt(p, userId)
		if p.IsShared && !p.IsRolePrompt {
			var sharerName string
			err := dbaccess.Get().Get(&sharerName, "select name from t_user where id = ?", *p.CreatedBy)
			if err == nil && sharerName != "" {
				p.SharedByName = sharerName + " 分享"
			} else {
				p.SharedByName = "他人分享"
			}
		}
	}

	response.WriteOK(w, map[string]any{
		"items":    prompts,
		"total":    countResult,
		"page":     page,
		"pageSize": pageSize,
	})
}

func PromptListByRole(w http.ResponseWriter, r *http.Request) {
	if !CheckAdminPower(w, r) {
		return
	}
	roleId := httpx.Query(r, "roleId")
	if roleId == "" {
		response.WriteOK(w, []*Prompt{})
		return
	}

	prompts := []*Prompt{}
	err := dbaccess.Get().Select(&prompts,
		`select id, title, content, created_by, role_id, `+promptColumns+`, created_at, updated_at
		from t_prompt
		where role_id = ?
		order by updated_at desc`, roleId)
	if err != nil {
		log.Printf("查询角色提示词失败: %v", err)
		response.WriteErr(w, 200, 500, "操作失败")
		return
	}

	if prompts == nil {
		prompts = []*Prompt{}
	}

	for _, p := range prompts {
		if p.CreatedBy != nil && *p.CreatedBy != "" {
			var creatorName string
			err := dbaccess.Get().Get(&creatorName, "select name from t_user where id = ?", *p.CreatedBy)
			if err == nil && creatorName != "" {
				p.SharedByName = creatorName
			}
		}
	}

	response.WriteOK(w, prompts)
}

func PromptDetail(w http.ResponseWriter, r *http.Request) {
	id := httpx.Query(r, "id")
	if id == "" {
		response.WriteErr(w, http.StatusBadRequest, 400, "缺少 id 参数")
		return
	}

	userId := getCurrentUserId(w, r)

	prompt := &Prompt{}
	err := dbaccess.Get().Get(prompt, "select id, title, content, created_by, role_id, `schemas`, `tables`, created_at, updated_at from t_prompt where id = ?", id)
	if err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "提示词不存在")
		return
	}

	// 读取权限：管理员 / 创建者 / 同角色 / 被分享用户。
	// 不满足时不能返回正文与分享名单，避免通过 id 枚举他人提示词。
	roleIDs := promptUserRoleIDs(userId)
	sharedToMe := promptSharedToMe(id, userId)
	if !canReadPrompt(prompt, userId, roleIDs, sharedToMe) {
		response.WriteErr(w, http.StatusForbidden, 403, "无权查看该提示词")
		return
	}

	// 分享名单只对可写用户（创建者/管理员）展示，避免泄露其他接收者。
	if canWritePrompt(prompt, userId, roleIDs) {
		sharedToIds := []string{}
		dbaccess.Get().Select(&sharedToIds, "select shared_to from t_prompt_share where prompt_id = ?", id)
		prompt.SharedUserIds = sharedToIds

		if len(sharedToIds) > 0 {
			users := []struct {
				Id        string `db:"id"`
				Name      string `db:"name"`
				LoginName string `db:"login_name"`
			}{}
			// IN (?) 必须经 sqlx.In 展开切片参数，否则会被当成单个不支持的类型。
			query, args, inErr := sqlx.In("select id, name, login_name from t_user where id in (?)", sharedToIds)
			if inErr == nil {
				if err := dbaccess.Get().Select(&users, dbaccess.Get().Rebind(query), args...); err != nil {
					log.Printf("查询分享用户失败: %v", err)
				}
			}
			prompt.SharedUsers = make([]SharedUser, 0, len(users))
			for _, u := range users {
				prompt.SharedUsers = append(prompt.SharedUsers, SharedUser{
					Id:        u.Id,
					Name:      u.Name,
					LoginName: u.LoginName,
				})
			}
		}
	}

	response.WriteOK(w, prompt)
}

func SavePrompt(w http.ResponseWriter, r *http.Request) {
	userId := getCurrentUserId(w, r)
	req := &PromptSave{}
	if err := jsonutil.UnmarshalJson(r.Body, req); err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "请求参数解析失败")
		return
	}

	title, err := normalizePromptTitle(req.Title)
	if err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	content, err := normalizePromptContent(req.Content)
	if err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	sharedUserIds, err := normalizePromptSharedUserIDs(req.SharedUserIds)
	if err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, err.Error())
		return
	}
	req.RoleId = strings.TrimSpace(req.RoleId)
	// 分享给自己没有意义；角色提示词按角色分发，不接受单独分享。
	sharedUserIds = excludeUserID(sharedUserIds, userId)
	sharedUserIds = effectiveSharedUserIDs(req.RoleId != "", sharedUserIds)

	isAdmin := isUserAdmin(userId)
	roleIDs := promptUserRoleIDs(userId)

	if req.Id == "" {
		// 新增：角色提示词仅管理员可建，普通用户只能建个人提示词。
		if req.RoleId != "" && !isAdmin {
			response.WriteErr(w, http.StatusForbidden, 403, "无权创建角色提示词")
			return
		}
		if req.RoleId != "" && !promptRoleExists(req.RoleId) {
			response.WriteErr(w, http.StatusBadRequest, 400, "角色不存在")
			return
		}
	} else {
		existing := &Prompt{}
		if err := dbaccess.Get().Get(existing, "select id, created_by, role_id from t_prompt where id = ?", req.Id); err != nil {
			response.WriteErr(w, http.StatusBadRequest, 400, "提示词不存在")
			return
		}
		if !canWritePrompt(existing, userId, roleIDs) {
			response.WriteErr(w, http.StatusForbidden, 403, "无权修改该提示词")
			return
		}
		// 普通用户不得把个人提示词改成角色提示词，也不得改动既有角色归属。
		if !isAdmin && req.RoleId != "" {
			response.WriteErr(w, http.StatusForbidden, 403, "无权修改角色提示词")
			return
		}
		if req.RoleId != "" && !promptRoleExists(req.RoleId) {
			response.WriteErr(w, http.StatusBadRequest, 400, "角色不存在")
			return
		}
	}

	if len(sharedUserIds) > 0 && !promptUsersExist(sharedUserIds) {
		response.WriteErr(w, http.StatusBadRequest, 400, "分享用户不存在")
		return
	}

	now := time.Now().Format("2006-01-02 15:04:05")

	tx, err := dbaccess.Get().Beginx()
	if err != nil {
		log.Printf("开始提示词事务失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}
	defer tx.Rollback()

	var roleId any
	if req.RoleId != "" {
		roleId = req.RoleId
	}

	var schemasVal any
	if len(req.ConnSchemas) > 0 {
		csBytes, err := json.Marshal(req.ConnSchemas)
		if err == nil {
			schemasVal = string(csBytes)
		}
	}

	var tablesVal any
	if len(req.Tables) > 0 {
		tBytes, err := json.Marshal(req.Tables)
		if err == nil {
			tablesVal = string(tBytes)
		}
	}

	if req.Id == "" {
		req.Id = idgen.RandomStr()
		_, err := tx.Exec("insert into t_prompt (id, title, content, created_by, role_id, `schemas`, `tables`, created_at, updated_at) values (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			req.Id, title, content, userId, roleId, schemasVal, tablesVal, now, now)
		if err != nil {
			log.Printf("保存提示词失败: %v", err)
			response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
			return
		}
	} else {
		_, err := tx.Exec("update t_prompt set title = ?, content = ?, role_id = ?, `schemas` = ?, `tables` = ?, updated_at = ? where id = ?",
			title, content, roleId, schemasVal, tablesVal, now, req.Id)
		if err != nil {
			log.Printf("更新提示词失败: %v", err)
			response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
			return
		}
	}

	if _, err := tx.Exec("delete from t_prompt_share where prompt_id = ?", req.Id); err != nil {
		log.Printf("清理提示词分享失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}

	for _, sharedTo := range sharedUserIds {
		_, err := tx.Exec("insert into t_prompt_share (id, prompt_id, shared_by, shared_to) values (?, ?, ?, ?)",
			idgen.RandomStr(), req.Id, userId, sharedTo)
		if err != nil {
			log.Printf("保存提示词分享失败: %v", err)
			response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		log.Printf("保存提示词失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}
	response.WriteOK(w, "保存成功")
}

func DelPrompt(w http.ResponseWriter, r *http.Request) {
	userId := getCurrentUserId(w, r)
	id := httpx.Query(r, "id")
	if id == "" {
		response.WriteErr(w, http.StatusBadRequest, 400, "缺少 id 参数")
		return
	}

	prompt := &Prompt{}
	err := dbaccess.Get().Get(prompt, "select id, created_by, role_id from t_prompt where id = ?", id)
	if err != nil {
		response.WriteErr(w, http.StatusBadRequest, 400, "提示词不存在")
		return
	}

	// 角色提示词仅管理员可删；个人提示词仅创建者或管理员可删。
	if !canDeletePrompt(prompt, userId) {
		response.WriteErr(w, http.StatusForbidden, 403, "无权删除该提示词")
		return
	}

	tx, err := dbaccess.Get().Beginx()
	if err != nil {
		log.Printf("开始提示词事务失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec("delete from t_prompt_share where prompt_id = ?", id); err != nil {
		log.Printf("删除提示词分享失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}
	_, err = tx.Exec("delete from t_prompt where id = ?", id)
	if err != nil {
		log.Printf("删除提示词失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}

	err = tx.Commit()
	if err != nil {
		log.Printf("删除提示词失败: %v", err)
		response.WriteErr(w, http.StatusInternalServerError, 500, "操作失败")
		return
	}
	response.WriteOK(w, "删除成功")
}
