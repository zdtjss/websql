package webauthn

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"testing"
)

const (
	testRPID       = "localhost"
	testOrigin     = "http://localhost:5173"
	testChallenge  = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	otherChallenge = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
)

func TestVerifyES256Registration(t *testing.T) {
	key := generateECKey(t)
	credID := randomBytes(t, 32)
	credIDText := Base64URLEncode(credID)
	authData := registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x45, 0)
	clientData := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")

	result, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientData), Base64URLEncode(authData),
		spkiBase64(t, &key.PublicKey), AlgES256)
	if err != nil {
		t.Fatalf("ES256 注册校验应通过：%v", err)
	}
	if result.CredentialID != credIDText {
		t.Errorf("credentialId = %q, want %q", result.CredentialID, credIDText)
	}
	if result.Algorithm != "ES256" {
		t.Errorf("algorithm = %q, want ES256", result.Algorithm)
	}
	if result.SignCount != 0 {
		t.Errorf("signCount = %d, want 0", result.SignCount)
	}
}

func TestVerifyES256Assertion(t *testing.T) {
	key := generateECKey(t)
	authData := assertionAuthData(testRPID, 0x05, 7)
	clientData := clientDataJSON("webauthn.get", testChallenge, testOrigin, false, "")
	signature := signES256(t, key, authData, clientData)

	signCount, err := VerifyAssertion(testChallenge, testRPID, testOrigin,
		spkiBase64(t, &key.PublicKey), "ES256",
		Base64URLEncode(clientData), Base64URLEncode(authData), Base64URLEncode(signature))
	if err != nil {
		t.Fatalf("ES256 断言校验应通过：%v", err)
	}
	if signCount != 7 {
		t.Errorf("signCount = %d, want 7", signCount)
	}
}

func TestRejectTamperedAssertion(t *testing.T) {
	key := generateECKey(t)
	authData := assertionAuthData(testRPID, 0x05, 1)
	clientData := clientDataJSON("webauthn.get", testChallenge, testOrigin, false, "")
	signature := signES256(t, key, authData, clientData)
	pub := spkiBase64(t, &key.PublicKey)

	if _, err := VerifyAssertion(otherChallenge, testRPID, testOrigin, pub, "ES256",
		Base64URLEncode(clientData), Base64URLEncode(authData), Base64URLEncode(signature)); err == nil {
		t.Error("错误 challenge 应被拒绝")
	}
	if _, err := VerifyAssertion(testChallenge, testRPID, "http://evil.example.com", pub, "ES256",
		Base64URLEncode(clientData), Base64URLEncode(authData), Base64URLEncode(signature)); err == nil {
		t.Error("错误 origin 应被拒绝")
	}
	tampered := append([]byte(nil), authData...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := VerifyAssertion(testChallenge, testRPID, testOrigin, pub, "ES256",
		Base64URLEncode(clientData), Base64URLEncode(tampered), Base64URLEncode(signature)); err == nil {
		t.Error("篡改 authenticatorData 应被拒绝")
	}
}

func TestRejectWithoutUserVerification(t *testing.T) {
	key := generateECKey(t)
	credID := randomBytes(t, 16)
	credIDText := Base64URLEncode(credID)
	clientDataCreate := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")
	// flags = UP | AT，缺少 UV
	authDataNoUV := registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x41, 0)
	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate), Base64URLEncode(authDataNoUV),
		spkiBase64(t, &key.PublicKey), AlgES256); err == nil {
		t.Error("缺少 UV 的注册应被拒绝")
	}

	assertionData := assertionAuthData(testRPID, 0x01, 0) // 仅 UP
	clientDataGet := clientDataJSON("webauthn.get", testChallenge, testOrigin, false, "")
	signature := signES256(t, key, assertionData, clientDataGet)
	if _, err := VerifyAssertion(testChallenge, testRPID, testOrigin, spkiBase64(t, &key.PublicKey), "ES256",
		Base64URLEncode(clientDataGet), Base64URLEncode(assertionData), Base64URLEncode(signature)); err == nil {
		t.Error("缺少 UV 的断言应被拒绝")
	}
}

func TestRejectRPIDAndCredentialMismatch(t *testing.T) {
	key := generateECKey(t)
	credID := randomBytes(t, 16)
	credIDText := Base64URLEncode(credID)
	otherCredIDText := Base64URLEncode(randomBytes(t, 16))
	clientDataCreate := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")
	authData := registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x45, 0)
	pub := spkiBase64(t, &key.PublicKey)

	if _, err := VerifyRegistration(testChallenge, "other.rp.id", testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate), Base64URLEncode(authData), pub, AlgES256); err == nil {
		t.Error("rpId 不匹配应被拒绝")
	}
	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		otherCredIDText, otherCredIDText, Base64URLEncode(clientDataCreate), Base64URLEncode(authData), pub, AlgES256); err == nil {
		t.Error("credentialId 不一致应被拒绝")
	}
}

func TestRejectTopOriginBackupFlagsAndAssertionATFlag(t *testing.T) {
	key := generateECKey(t)
	credID := randomBytes(t, 16)
	credIDText := Base64URLEncode(credID)
	pub := spkiBase64(t, &key.PublicKey)

	clientDataWithTopOrigin := clientDataJSON("webauthn.create", testChallenge, testOrigin, true, "http://evil.example.com")
	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataWithTopOrigin),
		Base64URLEncode(registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x45, 0)),
		pub, AlgES256); err == nil {
		t.Error("crossOrigin/topOrigin 应被拒绝")
	}

	clientDataCreate := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")
	// BE=0 但 BS=1
	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate),
		Base64URLEncode(registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x55, 0)),
		pub, AlgES256); err == nil {
		t.Error("BE=0/BS=1 非法标记应被拒绝")
	}

	assertionData := assertionAuthData(testRPID, 0x45, 1) // UP | UV | AT
	clientDataGet := clientDataJSON("webauthn.get", testChallenge, testOrigin, false, "")
	signature := signES256(t, key, assertionData, clientDataGet)
	if _, err := VerifyAssertion(testChallenge, testRPID, testOrigin, pub, "ES256",
		Base64URLEncode(clientDataGet), Base64URLEncode(assertionData), Base64URLEncode(signature)); err == nil {
		t.Error("断言携带 AT 标记应被拒绝")
	}
}

func TestToleratesBOMAndVerifiesUserHandle(t *testing.T) {
	key := generateECKey(t)
	credID := randomBytes(t, 16)
	credIDText := Base64URLEncode(credID)
	clientData := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")
	withBOM := append([]byte{0xEF, 0xBB, 0xBF}, clientData...)

	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(withBOM),
		Base64URLEncode(registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x45, 0)),
		spkiBase64(t, &key.PublicKey), AlgES256); err != nil {
		t.Fatalf("带 UTF-8 BOM 的 clientDataJSON 应兼容：%v", err)
	}

	storedHandle := "opaque-user-handle"
	assertionHandle := Base64URLEncode([]byte(storedHandle))
	if err := VerifyUserHandle(assertionHandle, storedHandle, true); err != nil {
		t.Errorf("匹配的 userHandle 应通过：%v", err)
	}
	if err := VerifyUserHandle("", storedHandle, false); err != nil {
		t.Errorf("非必需时允许省略 userHandle：%v", err)
	}
	if err := VerifyUserHandle("", storedHandle, true); err == nil {
		t.Error("必需时缺少 userHandle 应被拒绝")
	}
	if err := VerifyUserHandle(Base64URLEncode([]byte("other")), storedHandle, false); err == nil {
		t.Error("不一致的 userHandle 应被拒绝")
	}
}

func TestRejectMissingOrMismatchedCOSEPublicKey(t *testing.T) {
	key := generateECKey(t)
	otherKey := generateECKey(t)
	credID := randomBytes(t, 16)
	credIDText := Base64URLEncode(credID)
	clientDataCreate := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")

	// authData 缺少 COSE credentialPublicKey
	base := registrationAuthDataBase(testRPID, credID, 0x45, 0)
	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate), Base64URLEncode(base),
		spkiBase64(t, &key.PublicKey), AlgES256); err == nil {
		t.Error("缺少 COSE 公钥应被拒绝")
	}

	// authData 公钥属于 key，但提交 otherKey 的 SPKI 公钥
	authData := registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x45, 0)
	if _, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate), Base64URLEncode(authData),
		spkiBase64(t, &otherKey.PublicKey), AlgES256); err == nil {
		t.Error("公钥与认证器数据不一致应被拒绝")
	}
}

func TestAcceptsMaxLengthCredentialID(t *testing.T) {
	key := generateECKey(t)
	credID := randomBytes(t, 1023)
	credIDText := Base64URLEncode(credID)
	if len(credIDText) != 1364 {
		t.Fatalf("1023 字节 base64url 长度 = %d, want 1364", len(credIDText))
	}
	clientDataCreate := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")
	result, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate),
		Base64URLEncode(registrationAuthData(t, credID, ecCOSEKey(t, &key.PublicKey), 0x45, 0)),
		spkiBase64(t, &key.PublicKey), AlgES256)
	if err != nil {
		t.Fatalf("1023 字节 credentialId 应通过：%v", err)
	}
	if len(result.CredentialID) != 1364 {
		t.Errorf("result credentialId 长度 = %d, want 1364", len(result.CredentialID))
	}
}

func TestVerifyRS256RegistrationAndAssertion(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成 RSA 密钥失败：%v", err)
	}
	credID := randomBytes(t, 16)
	credIDText := Base64URLEncode(credID)
	clientDataCreate := clientDataJSON("webauthn.create", testChallenge, testOrigin, false, "")
	result, err := VerifyRegistration(testChallenge, testRPID, testOrigin,
		credIDText, credIDText, Base64URLEncode(clientDataCreate),
		Base64URLEncode(registrationAuthData(t, credID, rsaCOSEKey(&key.PublicKey), 0x45, 0)),
		spkiBase64(t, &key.PublicKey), AlgRS256)
	if err != nil {
		t.Fatalf("RS256 注册应通过：%v", err)
	}
	if result.Algorithm != "RS256" {
		t.Errorf("algorithm = %q, want RS256", result.Algorithm)
	}

	authData := assertionAuthData(testRPID, 0x05, 3)
	clientDataGet := clientDataJSON("webauthn.get", testChallenge, testOrigin, false, "")
	signature := signRS256(t, key, authData, clientDataGet)
	signCount, err := VerifyAssertion(testChallenge, testRPID, testOrigin,
		spkiBase64(t, &key.PublicKey), "RS256",
		Base64URLEncode(clientDataGet), Base64URLEncode(authData), Base64URLEncode(signature))
	if err != nil {
		t.Fatalf("RS256 断言应通过：%v", err)
	}
	if signCount != 3 {
		t.Errorf("signCount = %d, want 3", signCount)
	}
}

func TestHashCredentialIDCanonicalizes(t *testing.T) {
	raw := randomBytes(t, 32)
	canonical := Base64URLEncode(raw)
	padded := canonical + "="
	got, err := HashCredentialID(padded)
	if err != nil {
		t.Fatalf("HashCredentialID 失败：%v", err)
	}
	if want := HashCanonicalCredentialID(canonical); got != want {
		t.Errorf("hash = %s, want %s", got, want)
	}
}

func TestVerificationErrorIs(t *testing.T) {
	_, err := VerifyRegistration("", "", "", "", "", "", "", "", 0)
	if err == nil || !errors.Is(err, ErrVerification) {
		t.Errorf("应返回可识别的校验错误：%v", err)
	}
}

func generateECKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("生成 EC 密钥失败：%v", err)
	}
	return key
}

func spkiBase64(t *testing.T, pub any) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatalf("编码 SPKI 公钥失败：%v", err)
	}
	return Base64URLEncode(der)
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("生成随机字节失败：%v", err)
	}
	return b
}

func clientDataJSON(typ, challenge, origin string, crossOrigin bool, topOrigin string) []byte {
	payload := map[string]any{
		"type":        typ,
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": crossOrigin,
	}
	if topOrigin != "" {
		payload["topOrigin"] = topOrigin
	}
	data, _ := json.Marshal(payload)
	return data
}

func registrationAuthDataBase(rpID string, credentialID []byte, flags byte, signCount uint32) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	out := make([]byte, authDataCredIDOffset+len(credentialID))
	copy(out[:32], rpHash[:])
	out[32] = flags
	binary.BigEndian.PutUint32(out[33:37], signCount)
	// aaguid 37..52 全 0
	binary.BigEndian.PutUint16(out[53:55], uint16(len(credentialID)))
	copy(out[55:], credentialID)
	return out
}

func registrationAuthData(t *testing.T, credentialID, coseKey []byte, flags byte, signCount uint32) []byte {
	t.Helper()
	base := registrationAuthDataBase(testRPID, credentialID, flags, signCount)
	return append(base, coseKey...)
}

func assertionAuthData(rpID string, flags byte, signCount uint32) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	out := make([]byte, 37)
	copy(out[:32], rpHash[:])
	out[32] = flags
	binary.BigEndian.PutUint32(out[33:37], signCount)
	return out
}

func signES256(t *testing.T, key *ecdsa.PrivateKey, authData, clientData []byte) []byte {
	t.Helper()
	digest := assertionDigest(authData, clientData)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatalf("ES256 签名失败：%v", err)
	}
	return sig
}

func signRS256(t *testing.T, key *rsa.PrivateKey, authData, clientData []byte) []byte {
	t.Helper()
	digest := assertionDigest(authData, clientData)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("RS256 签名失败：%v", err)
	}
	return sig
}

func assertionDigest(authData, clientData []byte) [32]byte {
	clientHash := sha256.Sum256(clientData)
	buf := make([]byte, 0, len(authData)+len(clientHash))
	buf = append(buf, authData...)
	buf = append(buf, clientHash[:]...)
	return sha256.Sum256(buf)
}

func ecCOSEKey(t *testing.T, pub *ecdsa.PublicKey) []byte {
	t.Helper()
	point, err := pub.Bytes()
	if err != nil || len(point) != 65 {
		t.Fatalf("编码 EC 公钥点失败：%v", err)
	}
	x := point[1:33]
	y := point[33:65]
	var out bytes.Buffer
	writeCBORHead(&out, 5, 5)
	writeCBORInt(&out, 1)
	writeCBORInt(&out, 2)
	writeCBORInt(&out, 3)
	writeCBORInt(&out, AlgES256)
	writeCBORInt(&out, -1)
	writeCBORInt(&out, 1)
	writeCBORInt(&out, -2)
	writeCBORBytes(&out, x)
	writeCBORInt(&out, -3)
	writeCBORBytes(&out, y)
	return out.Bytes()
}

func rsaCOSEKey(pub *rsa.PublicKey) []byte {
	var out bytes.Buffer
	writeCBORHead(&out, 5, 4)
	writeCBORInt(&out, 1)
	writeCBORInt(&out, 3)
	writeCBORInt(&out, 3)
	writeCBORInt(&out, AlgRS256)
	writeCBORInt(&out, -1)
	writeCBORBytes(&out, unsignedBytes(pub.N))
	writeCBORInt(&out, -2)
	writeCBORBytes(&out, unsignedBytes(big.NewInt(int64(pub.E))))
	return out.Bytes()
}

func unsignedBytes(value *big.Int) []byte {
	b := value.Bytes()
	if len(b) > 1 && b[0] == 0 {
		return b[1:]
	}
	return b
}

func writeCBORHead(out *bytes.Buffer, major byte, value uint64) {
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
	case value <= 0xFFFFFFFF:
		out.WriteByte(prefix | 26)
		_ = binary.Write(out, binary.BigEndian, uint32(value))
	default:
		out.WriteByte(prefix | 27)
		_ = binary.Write(out, binary.BigEndian, value)
	}
}

func writeCBORInt(out *bytes.Buffer, value int64) {
	if value >= 0 {
		writeCBORHead(out, 0, uint64(value))
		return
	}
	writeCBORHead(out, 1, uint64(-1-value))
}

func writeCBORBytes(out *bytes.Buffer, b []byte) {
	writeCBORHead(out, 2, uint64(len(b)))
	out.Write(b)
}

var _ = fmt.Sprintf
