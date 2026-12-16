package admin

import (
	"log"
	"websql/internal/pkg/dbaccess"

	"github.com/jmoiron/sqlx"
)

// promptUserRoleIDs 返回当前用户的角色 ID（用于判断角色提示词可读）。
func promptUserRoleIDs(userId string) []string {
	roleIDs := []string{}
	if err := dbaccess.Get().Select(&roleIDs, "select role_id from t_user_role where user_id = ?", userId); err != nil {
		log.Printf("查询用户角色失败: %v", err)
		return nil
	}
	return roleIDs
}

// promptSharedToMe 判断提示词是否分享给当前用户。
func promptSharedToMe(promptId, userId string) bool {
	var count int
	if err := dbaccess.Get().Get(&count, "select count(*) from t_prompt_share where prompt_id = ? and shared_to = ?", promptId, userId); err != nil {
		log.Printf("查询提示词分享关系失败: %v", err)
		return false
	}
	return count > 0
}

// promptRoleExists 校验角色 ID 是否存在，避免写入孤儿角色 ID。
func promptRoleExists(roleId string) bool {
	var count int
	if err := dbaccess.Get().Get(&count, "select count(*) from t_role where id = ?", roleId); err != nil {
		log.Printf("校验角色失败: %v", err)
		return false
	}
	return count > 0
}

// promptUsersExist 校验分享目标用户是否全部存在。
func promptUsersExist(userIds []string) bool {
	if len(userIds) == 0 {
		return true
	}
	// IN (?) 必须经 sqlx.In 展开切片参数，否则查询会直接失败并误判为“用户不存在”。
	query, args, err := sqlx.In("select count(*) from t_user where id in (?)", userIds)
	if err != nil {
		log.Printf("构造分享用户查询失败: %v", err)
		return false
	}
	var count int
	if err := dbaccess.Get().Get(&count, dbaccess.Get().Rebind(query), args...); err != nil {
		log.Printf("校验分享用户失败: %v", err)
		return false
	}
	return count == len(userIds)
}
