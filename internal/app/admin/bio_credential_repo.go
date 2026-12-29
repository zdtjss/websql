package admin

import (
	"database/sql"
	"errors"

	"websql/internal/pkg/dbaccess"
)

// BioCredential 用户生物识别（WebAuthn）凭证。
// 每个用户在每个终端类型（pc / mobile）最多绑定一条有效凭证；
// 服务端保存公钥与签名计数器，登录时必须校验 WebAuthn 断言签名，不能仅凭 credentialId 登录。
type BioCredential struct {
	Id               string `db:"id" json:"id"`
	UserId           string `db:"user_id" json:"userId"`
	ClientType       string `db:"client_type" json:"clientType"`
	UserHandle       string `db:"user_handle" json:"-"`
	CredentialId     string `db:"credential_id" json:"credentialId"`
	CredentialIdHash string `db:"credential_id_hash" json:"-"`
	PublicKey        string `db:"public_key" json:"-"`
	Algorithm        string `db:"algorithm" json:"algorithm"`
	SignCount        int64  `db:"sign_count" json:"signCount"`
	Transports       string `db:"transports" json:"transports"`
	IsValid          int    `db:"is_valid" json:"isValid"`
}

const bioCredentialColumns = `id, user_id, client_type, coalesce(user_handle, '') as user_handle,
	credential_id, credential_id_hash, public_key, algorithm, sign_count,
	coalesce(transports, '') as transports, is_valid`

func getBioCredentialByHash(credentialIdHash string) (*BioCredential, error) {
	var credential BioCredential
	err := dbaccess.Get().Get(&credential,
		"select "+bioCredentialColumns+" from t_user_bio_credential where credential_id_hash = ? and is_valid = 1 limit 1",
		credentialIdHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &credential, nil
}

func getBioCredentialByUserAndClient(userId, clientType string) (*BioCredential, error) {
	var credential BioCredential
	err := dbaccess.Get().Get(&credential,
		"select "+bioCredentialColumns+" from t_user_bio_credential where user_id = ? and client_type = ? limit 1",
		userId, clientType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &credential, nil
}

func insertBioCredential(credential *BioCredential) error {
	_, err := dbaccess.Get().Exec(`insert into t_user_bio_credential
		(id, user_id, client_type, user_handle, credential_id, credential_id_hash, public_key, algorithm, sign_count, transports, is_valid)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		credential.Id, credential.UserId, credential.ClientType, credential.UserHandle,
		credential.CredentialId, credential.CredentialIdHash, credential.PublicKey,
		credential.Algorithm, credential.SignCount, credential.Transports, credential.IsValid)
	return err
}

func updateBioCredential(credential *BioCredential) (int64, error) {
	result, err := dbaccess.Get().Exec(`update t_user_bio_credential
		set user_handle = ?, credential_id = ?, credential_id_hash = ?, public_key = ?,
		    algorithm = ?, sign_count = ?, transports = ?, is_valid = ?, updated_at = CURRENT_TIMESTAMP
		where id = ?`,
		credential.UserHandle, credential.CredentialId, credential.CredentialIdHash,
		credential.PublicKey, credential.Algorithm, credential.SignCount,
		credential.Transports, credential.IsValid, credential.Id)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func updateBioSignCount(id string, signCount int64) error {
	_, err := dbaccess.Get().Exec(
		"update t_user_bio_credential set sign_count = ?, updated_at = CURRENT_TIMESTAMP where id = ?",
		signCount, id)
	return err
}

func disableBioCredential(userId, clientType string) error {
	_, err := dbaccess.Get().Exec(
		"update t_user_bio_credential set is_valid = 0, updated_at = CURRENT_TIMESTAMP where user_id = ? and client_type = ?",
		userId, clientType)
	return err
}
