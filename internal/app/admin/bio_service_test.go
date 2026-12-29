package admin

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"websql/internal/config"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/webauthn"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

func setupBioTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	db.SetMaxOpenConns(1)
	stmts := []string{
		`create table t_user (id text primary key, name text, login_name text, pwd text, bio text)`,
		`insert into t_user (id, name, login_name, pwd, bio) values ('u1', 'Alice', 'alice', 'x', '')`,
		`create table t_user_bio_credential (
			id text primary key, user_id text not null, client_type text not null default 'pc',
			user_handle text not null default '', credential_id text not null, credential_id_hash text not null,
			public_key text not null, algorithm text not null, sign_count integer not null default 0,
			transports text default '', is_valid integer not null default 1,
			created_at datetime default current_timestamp, updated_at datetime default current_timestamp)`,
		`create unique index uk_bio_credential_hash on t_user_bio_credential(credential_id_hash)`,
		`create unique index uk_bio_user_client on t_user_bio_credential(user_id, client_type)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("初始化测试库失败：%v", err)
		}
	}
	dbaccess.Init(db)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		_ = db.Close()
	})
	oldCfg := config.Get()
	config.SetActive(&config.Config{IsRemote: true})
	t.Cleanup(func() { config.SetActive(oldCfg) })
	return db
}

func TestBioRegisterLoginAndUnbind(t *testing.T) {
	db := setupBioTestDB(t)
	const origin = "http://localhost:5173"
	newRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/login/bio/challenge", nil)
		req.Header.Set("Origin", origin)
		return req
	}

	user := &User{Id: "u1", LoginName: "alice", Name: "Alice"}
	registerChallenge, err := createBioRegisterChallenge(newRequest(), user, "pc")
	if err != nil {
		t.Fatalf("签发注册 challenge 失败：%v", err)
	}
	challenge := registerChallenge["challenge"].(string)
	challengeID := registerChallenge["challengeId"].(string)
	userHandle := registerChallenge["userId"].(string)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("生成 EC 密钥失败：%v", err)
	}
	credentialID := []byte("credential-id-0001")
	credentialIDText := webauthn.Base64URLEncode(credentialID)
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("编码 SPKI 公钥失败：%v", err)
	}
	authData := testRegistrationAuthData(t, "localhost", credentialID, key, 0x45, 0)
	clientData := testClientDataJSON(t, "webauthn.create", challenge, origin)

	err = registerBio(newRequest(), user.Id, bioRegistrationRequest{
		ClientType:        "pc",
		ChallengeId:       challengeID,
		CredentialId:      credentialIDText,
		RawId:             credentialIDText,
		ClientDataJSON:    webauthn.Base64URLEncode(clientData),
		AuthenticatorData: webauthn.Base64URLEncode(authData),
		PublicKey:         webauthn.Base64URLEncode(spki),
		PublicKeyAlg:      webauthn.AlgES256,
		Transports:        []string{"internal"},
	})
	if err != nil {
		t.Fatalf("注册生物识别失败：%v", err)
	}

	var stored struct {
		UserHandle string `db:"user_handle"`
		Algorithm  string `db:"algorithm"`
		SignCount  int64  `db:"sign_count"`
		IsValid    int    `db:"is_valid"`
	}
	if err := db.Get(&stored, `select user_handle, algorithm, sign_count, is_valid
		from t_user_bio_credential where user_id = 'u1' and client_type = 'pc'`); err != nil {
		t.Fatalf("读取生物识别凭证失败：%v", err)
	}
	if stored.UserHandle != userHandle || stored.Algorithm != "ES256" || stored.IsValid != 1 {
		t.Fatalf("凭证保存内容异常：%+v", stored)
	}

	bound, err := isBioBound("u1", "pc")
	if err != nil || !bound {
		t.Fatalf("注册后应处于已绑定状态：bound=%v err=%v", bound, err)
	}

	loginChallenge, err := createBioLoginChallenge(newRequest(), "pc", credentialIDText)
	if err != nil {
		t.Fatalf("签发登录 challenge 失败：%v", err)
	}
	loginChallengeText := loginChallenge["challenge"].(string)
	loginChallengeID := loginChallenge["challengeId"].(string)
	assertionAuthData := testAssertionAuthData("localhost", 0x05, 1)
	assertionClientData := testClientDataJSON(t, "webauthn.get", loginChallengeText, origin)
	clientHash := sha256.Sum256(assertionClientData)
	digest := sha256.Sum256(append(append([]byte(nil), assertionAuthData...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatalf("断言签名失败：%v", err)
	}
	loginInput := bioLoginInput{
		Key:         credentialIDText,
		ClientType:  "pc",
		ChallengeId: loginChallengeID,
		Assertion: &bioAssertionDTO{
			Id:                credentialIDText,
			RawId:             credentialIDText,
			ClientDataJSON:    webauthn.Base64URLEncode(assertionClientData),
			AuthenticatorData: webauthn.Base64URLEncode(assertionAuthData),
			Signature:         webauthn.Base64URLEncode(signature),
		},
	}
	credential, err := verifyBioLogin(newRequest(), loginInput)
	if err != nil {
		t.Fatalf("生物识别登录校验失败：%v", err)
	}
	if credential.UserId != "u1" {
		t.Fatalf("登录凭证归属用户 = %q, want u1", credential.UserId)
	}

	// 同一 challenge 不可复用
	if _, err := verifyBioLogin(newRequest(), loginInput); err == nil {
		t.Fatal("复用已消费的 challenge 应被拒绝")
	}

	if err := unbindBio("u1", "pc"); err != nil {
		t.Fatalf("解绑失败：%v", err)
	}
	bound, err = isBioBound("u1", "pc")
	if err != nil || bound {
		t.Fatalf("解绑后应为未绑定状态：bound=%v err=%v", bound, err)
	}
}

func testClientDataJSON(t *testing.T, typ, challenge, origin string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"type":        typ,
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("序列化 clientDataJSON 失败：%v", err)
	}
	return data
}

func testRegistrationAuthData(t *testing.T, rpID string, credentialID []byte, key *ecdsa.PrivateKey, flags byte, signCount uint32) []byte {
	t.Helper()
	rpHash := sha256.Sum256([]byte(rpID))
	out := make([]byte, 55+len(credentialID))
	copy(out[:32], rpHash[:])
	out[32] = flags
	binary.BigEndian.PutUint32(out[33:37], signCount)
	binary.BigEndian.PutUint16(out[53:55], uint16(len(credentialID)))
	copy(out[55:], credentialID)

	point, err := key.PublicKey.Bytes()
	if err != nil || len(point) != 65 {
		t.Fatalf("编码 EC 公钥点失败：%v", err)
	}
	var cose bytes.Buffer
	writeTestCBORHead(&cose, 5, 5)
	writeTestCBORInt(&cose, 1)
	writeTestCBORInt(&cose, 2)
	writeTestCBORInt(&cose, 3)
	writeTestCBORInt(&cose, webauthn.AlgES256)
	writeTestCBORInt(&cose, -1)
	writeTestCBORInt(&cose, 1)
	writeTestCBORInt(&cose, -2)
	writeTestCBORBytes(&cose, point[1:33])
	writeTestCBORInt(&cose, -3)
	writeTestCBORBytes(&cose, point[33:65])
	return append(out, cose.Bytes()...)
}

func testAssertionAuthData(rpID string, flags byte, signCount uint32) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	out := make([]byte, 37)
	copy(out[:32], rpHash[:])
	out[32] = flags
	binary.BigEndian.PutUint32(out[33:37], signCount)
	return out
}

func writeTestCBORHead(out *bytes.Buffer, major byte, value uint64) {
	prefix := major << 5
	switch {
	case value < 24:
		out.WriteByte(prefix | byte(value))
	case value <= 0xFF:
		out.WriteByte(prefix | 24)
		out.WriteByte(byte(value))
	case value <= 0xFFFF:
		out.WriteByte(prefix | 25)
		_ = binary.Write(out, binary.BigEndian, uint16(value))
	default:
		out.WriteByte(prefix | 26)
		_ = binary.Write(out, binary.BigEndian, uint32(value))
	}
}

func writeTestCBORInt(out *bytes.Buffer, value int64) {
	if value >= 0 {
		writeTestCBORHead(out, 0, uint64(value))
		return
	}
	writeTestCBORHead(out, 1, uint64(-1-value))
}

func writeTestCBORBytes(out *bytes.Buffer, data []byte) {
	writeTestCBORHead(out, 2, uint64(len(data)))
	out.Write(data)
}
