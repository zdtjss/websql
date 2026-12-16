package admin

import (
	"encoding/json"
	"errors"
)

// schemas、tables 是 MySQL/MariaDB 的保留字，SQL 中必须用反引号包裹列名；
// 这两个常量用于在反引号原始字符串里拼接，避免直接在模板里写反引号。
const (
	promptColumns      = "`schemas`, `tables`"
	promptColumnsAlias = "p.`schemas`, p.`tables`"
)

type Prompt struct {
	Id            string             `json:"id" db:"id"`
	Title         string             `json:"title" db:"title"`
	Content       string             `json:"content" db:"content"`
	CreatedBy     *string            `json:"createdBy" db:"created_by"`
	RoleId        *string            `json:"roleId" db:"role_id"`
	ConnSchemas   ConnSchemasJSON    `json:"connSchemas,omitempty" db:"schemas"`
	Tables        PromptTableRefJSON `json:"tables,omitempty" db:"tables"`
	RoleName      string             `json:"roleName,omitempty" db:"-"`
	CreatedAt     *string            `json:"createdAt,omitempty" db:"created_at"`
	UpdatedAt     *string            `json:"updatedAt,omitempty" db:"updated_at"`
	CurrentUserId string             `json:"currentUserId" db:"-"`
	IsShared      bool               `json:"isShared" db:"-"`
	IsRolePrompt  bool               `json:"isRolePrompt" db:"-"`
	CanEdit       bool               `json:"canEdit" db:"-"`
	CanDelete     bool               `json:"canDelete" db:"-"`
	SharedByName  string             `json:"sharedByName,omitempty" db:"-"`
	SharedUserIds []string           `json:"sharedUserIds,omitempty" db:"-"`
	SharedUsers   []SharedUser       `json:"sharedUsers,omitempty" db:"-"`
}

type ConnSchemaRef struct {
	ConnId string `json:"connId"`
	Schema string `json:"schema"`
}

type ConnSchemasJSON []ConnSchemaRef

func (cs *ConnSchemasJSON) Scan(src any) error {
	if src == nil {
		*cs = nil
		return nil
	}
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return errors.New("unsupported type for ConnSchemasJSON")
	}
	if len(b) == 0 {
		*cs = nil
		return nil
	}
	return json.Unmarshal(b, cs)
}

type PromptTableRef struct {
	Name    string `json:"name"`
	Comment string `json:"comment,omitempty"`
}

type PromptTableRefJSON []PromptTableRef

func (tr *PromptTableRefJSON) Scan(src any) error {
	if src == nil {
		*tr = nil
		return nil
	}
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return errors.New("unsupported type for PromptTableRefJSON")
	}
	if len(b) == 0 {
		*tr = nil
		return nil
	}
	raw := string(b)
	var oldFormat []string
	if err := json.Unmarshal(b, &oldFormat); err == nil {
		result := make([]PromptTableRef, len(oldFormat))
		for i, s := range oldFormat {
			result[i] = PromptTableRef{Name: s}
		}
		*tr = result
		return nil
	}
	return json.Unmarshal([]byte(raw), tr)
}

type StringArrayJSON []string

func (sa *StringArrayJSON) Scan(src any) error {
	if src == nil {
		*sa = nil
		return nil
	}
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return errors.New("unsupported type for StringArrayJSON")
	}
	if len(b) == 0 {
		*sa = nil
		return nil
	}
	return json.Unmarshal(b, sa)
}

type PromptSave struct {
	Id            string           `json:"id"`
	Title         string           `json:"title"`
	Content       string           `json:"content"`
	RoleId        string           `json:"roleId"`
	ConnSchemas   []ConnSchemaRef  `json:"connSchemas"`
	Tables        []PromptTableRef `json:"tables"`
	SharedUserIds []string         `json:"sharedUserIds"`
}

type PromptShare struct {
	Id       string `json:"id" db:"id"`
	PromptId string `json:"promptId" db:"prompt_id"`
	SharedBy string `json:"sharedBy" db:"shared_by"`
	SharedTo string `json:"sharedTo" db:"shared_to"`
}
