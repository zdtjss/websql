// Package webauthn 提供 WebAuthn 注册响应与登录断言的纯校验逻辑。
//
// 注册校验：clientDataJSON（type/challenge/origin）+ authenticatorData（rpIdHash/UP/UV/AT/凭证 ID）
// + COSE 公钥与提交的 SPKI 公钥一致性；登录校验：clientDataJSON + authenticatorData + 使用已保存公钥验签。
// 说明：不校验证书链（等同 attestation=none 的信任模型），但断言签名必须由已保存公钥验证通过。
package webauthn

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
)

// COSE 算法编号。
const (
	AlgES256 = -7
	AlgRS256 = -257
)

const (
	flagUP = 0x01
	flagUV = 0x04
	flagBE = 0x08
	flagBS = 0x10
	flagAT = 0x40

	authDataFlagOffset         = 32
	authDataSignCountOffset    = 33
	authDataCredIDLenOffset    = 53
	authDataCredIDOffset       = 55
	maxCredentialIDLength      = 1023
	maxCBORDepth               = 16
	maxCBORCollectionSize      = 64
	maxCOSEByteFieldLength     = 512
	maxCOSEExponentFieldLength = 16
)

// VerificationError 校验失败（内部使用，由上层转换为用户可见业务异常）。
type VerificationError struct {
	msg string
}

func (e *VerificationError) Error() string { return e.msg }

func fail(format string, args ...any) error {
	return &VerificationError{msg: fmt.Sprintf(format, args...)}
}

// RegistrationResult 注册校验结果。
type RegistrationResult struct {
	CredentialID string
	PublicKey    string
	Algorithm    string
	SignCount    int64
}

type clientData struct {
	jsonBytes []byte
	Type      string          `json:"type"`
	Challenge string          `json:"challenge"`
	Origin    string          `json:"origin"`
	TopOrigin string          `json:"topOrigin"`
	CrossRaw  json.RawMessage `json:"crossOrigin"`
}

// ExtractOrigin 仅提取 clientDataJSON 中的 origin（供上层先做站点来源校验）。
func ExtractOrigin(clientDataJSON string) (string, error) {
	cd, err := parseClientData(clientDataJSON)
	if err != nil {
		return "", err
	}
	return cd.Origin, nil
}

// VerifyRegistration 校验注册响应。
func VerifyRegistration(expectedChallenge, rpID, expectedOrigin,
	credentialID, rawID, clientDataJSON, authenticatorData, publicKey string,
	publicKeyAlgorithm int) (*RegistrationResult, error) {
	if credentialID == "" {
		return nil, fail("credentialId 为空")
	}
	if rawID == "" {
		return nil, fail("rawId 为空")
	}
	if publicKey == "" {
		return nil, fail("publicKey 为空")
	}
	if publicKeyAlgorithm == 0 {
		return nil, fail("缺少公钥算法")
	}
	cd, err := parseClientData(clientDataJSON)
	if err != nil {
		return nil, err
	}
	if cd.Type != "webauthn.create" {
		return nil, fail("clientData.type 不是 webauthn.create")
	}
	if err := verifyClientData(cd, expectedChallenge, expectedOrigin); err != nil {
		return nil, err
	}

	authData, err := DecodeBase64URL(authenticatorData, "authenticatorData 解码失败")
	if err != nil {
		return nil, err
	}
	if len(authData) < authDataCredIDOffset {
		return nil, fail("authenticatorData 长度不足")
	}
	if err := verifyRPIDHash(authData, rpID); err != nil {
		return nil, err
	}
	flags := authData[authDataFlagOffset]
	if flags&flagUP == 0 || flags&flagUV == 0 {
		return nil, fail("未完成用户验证（UP/UV 标记缺失）")
	}
	if err := verifyBackupFlags(flags); err != nil {
		return nil, err
	}
	if flags&flagAT == 0 {
		return nil, fail("缺少已认证凭证数据（AT 标记缺失）")
	}
	credIDLen := int(binary.BigEndian.Uint16(authData[authDataCredIDLenOffset : authDataCredIDLenOffset+2]))
	if credIDLen <= 0 || credIDLen > maxCredentialIDLength {
		return nil, fail("凭证 ID 长度非法")
	}
	credEnd := authDataCredIDOffset + credIDLen
	if len(authData) < credEnd {
		return nil, fail("authenticatorData 凭证 ID 截断")
	}
	authCredentialID := authData[authDataCredIDOffset:credEnd]
	submittedID, err := DecodeBase64URL(credentialID, "credentialId 解码失败")
	if err != nil {
		return nil, err
	}
	submittedRawID, err := DecodeBase64URL(rawID, "rawId 解码失败")
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare(authCredentialID, submittedID) != 1 ||
		subtle.ConstantTimeCompare(authCredentialID, submittedRawID) != 1 {
		return nil, fail("凭证 ID 与认证器数据不一致")
	}

	coseKey, err := parseCOSEPublicKey(authData, credEnd)
	if err != nil {
		return nil, err
	}
	if err := verifyPublicKeyBinding(coseKey, publicKey, publicKeyAlgorithm); err != nil {
		return nil, err
	}
	signCount := int64(binary.BigEndian.Uint32(authData[authDataSignCountOffset : authDataSignCountOffset+4]))
	return &RegistrationResult{
		CredentialID: Base64URLEncode(authCredentialID),
		PublicKey:    publicKey,
		Algorithm:    algorithmName(publicKeyAlgorithm),
		SignCount:    signCount,
	}, nil
}

// VerifyAssertion 校验登录断言签名，返回断言中的签名计数器。
func VerifyAssertion(expectedChallenge, rpID, expectedOrigin,
	publicKey, algorithm, clientDataJSON, authenticatorData, signature string) (int64, error) {
	if signature == "" {
		return 0, fail("signature 为空")
	}
	cd, err := parseClientData(clientDataJSON)
	if err != nil {
		return 0, err
	}
	if cd.Type != "webauthn.get" {
		return 0, fail("clientData.type 不是 webauthn.get")
	}
	if err := verifyClientData(cd, expectedChallenge, expectedOrigin); err != nil {
		return 0, err
	}

	authData, err := DecodeBase64URL(authenticatorData, "authenticatorData 解码失败")
	if err != nil {
		return 0, err
	}
	if len(authData) < authDataSignCountOffset+4 {
		return 0, fail("authenticatorData 长度不足")
	}
	if err := verifyRPIDHash(authData, rpID); err != nil {
		return 0, err
	}
	flags := authData[authDataFlagOffset]
	if flags&flagUP == 0 || flags&flagUV == 0 {
		return 0, fail("未完成用户验证（UP/UV 标记缺失）")
	}
	if err := verifyBackupFlags(flags); err != nil {
		return 0, err
	}
	if flags&flagAT != 0 {
		return 0, fail("断言数据不应包含已认证凭证数据（AT 标记非法）")
	}

	key, err := parseStoredPublicKey(publicKey, algorithm)
	if err != nil {
		return 0, err
	}
	signatureBytes, err := DecodeBase64URL(signature, "signature 解码失败")
	if err != nil {
		return 0, err
	}
	clientDataHash := sha256.Sum256(cd.jsonBytes)
	signed := make([]byte, 0, len(authData)+len(clientDataHash))
	signed = append(signed, authData...)
	signed = append(signed, clientDataHash[:]...)
	digest := sha256.Sum256(signed)

	switch algorithm {
	case "ES256":
		ecKey, ok := key.(*ecdsa.PublicKey)
		if !ok {
			return 0, fail("公钥类型与 ES256 不匹配")
		}
		if !ecdsa.VerifyASN1(ecKey, digest[:], signatureBytes) {
			return 0, fail("签名验证未通过")
		}
	case "RS256":
		rsaKey, ok := key.(*rsa.PublicKey)
		if !ok {
			return 0, fail("公钥类型与 RS256 不匹配")
		}
		if err := rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], signatureBytes); err != nil {
			return 0, fail("签名验证未通过")
		}
	default:
		return 0, fail("不支持的签名算法：%s", algorithm)
	}
	return int64(binary.BigEndian.Uint32(authData[authDataSignCountOffset : authDataSignCountOffset+4])), nil
}

// HashCredentialID 计算 credentialId 的规范形式 SHA-256 摘要（十六进制）。
func HashCredentialID(credentialID string) (string, error) {
	decoded, err := DecodeBase64URL(credentialID, "credentialId 解码失败")
	if err != nil {
		return "", err
	}
	return HashCanonicalCredentialID(Base64URLEncode(decoded)), nil
}

// HashCanonicalCredentialID 计算已是规范 base64url 形式的 credentialId 摘要。
func HashCanonicalCredentialID(canonicalCredentialID string) string {
	sum := sha256.Sum256([]byte(canonicalCredentialID))
	return hex.EncodeToString(sum[:])
}

// VerifyUserHandle 校验断言中的 userHandle 是否与注册时保存的不透明 userHandle 一致。
//
// WebAuthn 规范要求：若认证流程开始前未识别用户（discoverable credential），userHandle 必须存在；
// 若已通过 credentialId 提示识别用户，userHandle 存在时仍需校验一致。
func VerifyUserHandle(assertionUserHandle, storedUserHandle string, required bool) error {
	if strings.TrimSpace(storedUserHandle) == "" {
		return fail("用户标识缺失")
	}
	if assertionUserHandle == "" {
		if required {
			return fail("缺少 userHandle")
		}
		return nil
	}
	actual, err := DecodeBase64URL(assertionUserHandle, "userHandle 解码失败")
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(actual, []byte(storedUserHandle)) != 1 {
		return fail("userHandle 不匹配")
	}
	return nil
}

// Base64URLEncode 返回无填充的 base64url 编码。
func Base64URLEncode(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// DecodeBase64URL 解码 base64url（兼容带填充与标准 base64 尾部填充）。
func DecodeBase64URL(value, errorMessage string) ([]byte, error) {
	if strings.TrimSpace(value) == "" {
		return nil, fail("%s", errorMessage)
	}
	normalized := strings.TrimSpace(value)
	normalized = strings.TrimRight(normalized, "=")
	if strings.ContainsAny(normalized, "+/") {
		return nil, fail("%s", errorMessage)
	}
	if len(normalized)%4 == 1 {
		return nil, fail("%s", errorMessage)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(normalized)
	if err != nil {
		return nil, fail("%s", errorMessage)
	}
	return decoded, nil
}

func verifyClientData(cd *clientData, expectedChallenge, expectedOrigin string) error {
	expectedChallengeBytes, err := DecodeBase64URL(expectedChallenge, "服务端 challenge 非法")
	if err != nil {
		return err
	}
	actualChallengeBytes, err := DecodeBase64URL(cd.Challenge, "clientData.challenge 非法")
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(expectedChallengeBytes, actualChallengeBytes) != 1 {
		return fail("challenge 不匹配")
	}
	if cd.Origin != expectedOrigin {
		return fail("origin 不匹配")
	}
	if isTruthyJSON(cd.CrossRaw) {
		return fail("不允许跨站验证")
	}
	// 本系统登录/注册入口均为顶层页面，不接受 iframe 场景的 topOrigin
	if strings.TrimSpace(cd.TopOrigin) != "" {
		return fail("不允许在 iframe 中验证")
	}
	return nil
}

func verifyBackupFlags(flags byte) error {
	// W3C WebAuthn 7.1 step 17 / 7.2 step 18：BE 未置位时 BS 不得置位
	if flags&flagBE == 0 && flags&flagBS != 0 {
		return fail("备份状态标记非法（BS 置位但 BE 未置位）")
	}
	return nil
}

func verifyRPIDHash(authData []byte, rpID string) error {
	expected := sha256.Sum256([]byte(rpID))
	if len(authData) < len(expected) || subtle.ConstantTimeCompare(expected[:], authData[:len(expected)]) != 1 {
		return fail("rpIdHash 不匹配")
	}
	return nil
}

func parseClientData(clientDataJSON string) (*clientData, error) {
	jsonBytes, err := DecodeBase64URL(clientDataJSON, "clientDataJSON 解码失败")
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimPrefix(jsonBytes, []byte{0xEF, 0xBB, 0xBF})
	var cd clientData
	if err := json.Unmarshal(trimmed, &cd); err != nil {
		return nil, fail("clientDataJSON 解析失败")
	}
	cd.jsonBytes = jsonBytes
	if strings.TrimSpace(cd.Type) == "" || strings.TrimSpace(cd.Challenge) == "" || strings.TrimSpace(cd.Origin) == "" {
		return nil, fail("clientDataJSON 缺少必要字段")
	}
	return &cd, nil
}

func isTruthyJSON(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == "false" {
		return false
	}
	if s == "true" {
		return true
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.EqualFold(s[1:len(s)-1], "true")
	}
	return false
}

func parseCOSEPublicKey(authData []byte, offset int) (map[int64]any, error) {
	if offset >= len(authData) {
		return nil, fail("缺少凭证公钥（COSE credentialPublicKey）")
	}
	reader := &cborReader{data: authData, pos: offset}
	decoded, err := reader.readItem(0)
	if err != nil {
		return nil, err
	}
	rawMap, ok := decoded.(map[int64]any)
	if !ok {
		return nil, fail("凭证公钥不是 COSE_Key 格式")
	}
	return rawMap, nil
}

func verifyPublicKeyBinding(coseKey map[int64]any, publicKey string, algorithm int) error {
	kty, err := requireCOSELong(coseKey, 1)
	if err != nil {
		return err
	}
	coseAlg, err := requireCOSELong(coseKey, 3)
	if err != nil {
		return err
	}
	if coseAlg != int64(algorithm) {
		return fail("公钥算法与认证器数据不一致")
	}
	parsedKey, err := parsePublicKey(publicKey, algorithm)
	if err != nil {
		return err
	}
	switch algorithm {
	case AlgES256:
		if kty != 2 {
			return fail("COSE 公钥类型与 ES256 不匹配")
		}
		crv, err := requireCOSELong(coseKey, -1)
		if err != nil {
			return err
		}
		if crv != 1 {
			return fail("COSE EC 公钥不是 P-256")
		}
		x, err := requireCOSEBytes(coseKey, -2, 32)
		if err != nil {
			return err
		}
		y, err := requireCOSEBytes(coseKey, -3, 32)
		if err != nil {
			return err
		}
		ecKey, ok := parsedKey.(*ecdsa.PublicKey)
		if !ok {
			return fail("公钥类型与 ES256 不匹配")
		}
		pointBytes, err := ecKey.Bytes()
		if err != nil || len(pointBytes) != 65 {
			return fail("公钥类型与 ES256 不匹配")
		}
		if subtle.ConstantTimeCompare(pointBytes[1:33], leftPad32(x)) != 1 ||
			subtle.ConstantTimeCompare(pointBytes[33:65], leftPad32(y)) != 1 {
			return fail("公钥与认证器数据中的 credentialPublicKey 不一致")
		}
	case AlgRS256:
		if kty != 3 {
			return fail("COSE 公钥类型与 RS256 不匹配")
		}
		modulus, err := requireCOSEBytes(coseKey, -1, maxCOSEByteFieldLength)
		if err != nil {
			return err
		}
		exponent, err := requireCOSEBytes(coseKey, -2, maxCOSEExponentFieldLength)
		if err != nil {
			return err
		}
		rsaKey, ok := parsedKey.(*rsa.PublicKey)
		if !ok {
			return fail("公钥类型与 RS256 不匹配")
		}
		if rsaKey.N.Cmp(new(big.Int).SetBytes(modulus)) != 0 ||
			big.NewInt(int64(rsaKey.E)).Cmp(new(big.Int).SetBytes(exponent)) != 0 {
			return fail("公钥与认证器数据中的 credentialPublicKey 不一致")
		}
	default:
		return fail("不支持的公钥算法：%d", algorithm)
	}
	return nil
}

// leftPad32 将不超过 32 字节的大端坐标左补零到固定 32 字节。
func leftPad32(value []byte) []byte {
	if len(value) >= 32 {
		return value
	}
	padded := make([]byte, 32)
	copy(padded[32-len(value):], value)
	return padded
}

func requireCOSELong(coseKey map[int64]any, label int64) (int64, error) {
	value, ok := coseKey[label]
	if !ok {
		return 0, fail("COSE 公钥缺少字段：%d", label)
	}
	longValue, ok := value.(int64)
	if !ok {
		return 0, fail("COSE 公钥字段类型非法：%d", label)
	}
	return longValue, nil
}

func requireCOSEBytes(coseKey map[int64]any, label int64, maxLength int) ([]byte, error) {
	value, ok := coseKey[label]
	if !ok {
		return nil, fail("COSE 公钥缺少字段：%d", label)
	}
	bytesValue, ok := value.([]byte)
	if !ok || len(bytesValue) == 0 || len(bytesValue) > maxLength {
		return nil, fail("COSE 公钥字段非法：%d", label)
	}
	return bytesValue, nil
}

func parsePublicKey(publicKey string, algorithm int) (any, error) {
	spki, err := DecodeBase64URL(publicKey, "publicKey 解码失败")
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return nil, fail("公钥解析失败")
	}
	switch algorithm {
	case AlgES256:
		ecKey, ok := key.(*ecdsa.PublicKey)
		if !ok {
			return nil, fail("公钥类型与 ES256 不匹配")
		}
		if ecKey.Curve != elliptic.P256() {
			return nil, fail("EC 公钥不是 P-256")
		}
		return ecKey, nil
	case AlgRS256:
		rsaKey, ok := key.(*rsa.PublicKey)
		if !ok {
			return nil, fail("公钥类型与 RS256 不匹配")
		}
		if rsaKey.N.BitLen() < 2048 {
			return nil, fail("RSA 公钥长度不足 2048 位")
		}
		return rsaKey, nil
	default:
		return nil, fail("不支持的公钥算法：%d", algorithm)
	}
}

func parseStoredPublicKey(publicKey, algorithm string) (any, error) {
	switch algorithm {
	case "ES256":
		return parsePublicKey(publicKey, AlgES256)
	case "RS256":
		return parsePublicKey(publicKey, AlgRS256)
	default:
		return nil, fail("不支持的签名算法：%s", algorithm)
	}
}

func algorithmName(algorithm int) string {
	switch algorithm {
	case AlgES256:
		return "ES256"
	case AlgRS256:
		return "RS256"
	default:
		return ""
	}
}

// cborReader 解析 COSE_Key 所需的最小 CBOR 读取器（支持整数、字节串、文本串、数组、map、tag 与简单值）。
// 不可信输入：所有长度/数量均检查边界，拒绝不定长编码、超深嵌套与超大数据。
type cborReader struct {
	data []byte
	pos  int
}

func (r *cborReader) readItem(depth int) (any, error) {
	if depth > maxCBORDepth {
		return nil, fail("CBOR 嵌套过深")
	}
	if r.pos >= len(r.data) {
		return nil, fail("COSE 公钥数据截断")
	}
	initial := r.data[r.pos]
	r.pos++
	major := initial >> 5
	additional := initial & 0x1F
	if major == 7 {
		return r.readSimple(additional)
	}
	arg, err := r.readArgument(additional)
	if err != nil {
		return nil, err
	}
	switch major {
	case 0:
		if arg > math.MaxInt64 {
			return nil, fail("CBOR 数值过大")
		}
		return int64(arg), nil
	case 1:
		if arg > math.MaxInt64 {
			return nil, fail("CBOR 数值过大")
		}
		return -1 - int64(arg), nil
	case 2:
		return r.readBytes(arg)
	case 3:
		raw, err := r.readBytes(arg)
		if err != nil {
			return nil, err
		}
		return string(raw), nil
	case 4:
		return r.readArray(arg, depth)
	case 5:
		return r.readMap(arg, depth)
	case 6:
		return r.readItem(depth + 1)
	default:
		return nil, fail("CBOR 类型非法")
	}
}

func (r *cborReader) readArgument(additional byte) (uint64, error) {
	if additional < 24 {
		return uint64(additional), nil
	}
	switch additional {
	case 24:
		return r.readUnsigned(1)
	case 25:
		return r.readUnsigned(2)
	case 26:
		return r.readUnsigned(4)
	case 27:
		return r.readUnsigned(8)
	default:
		return 0, fail("不支持的 CBOR 编码")
	}
}

func (r *cborReader) readUnsigned(length int) (uint64, error) {
	if r.pos+length > len(r.data) {
		return 0, fail("COSE 公钥数据截断")
	}
	var value uint64
	for i := 0; i < length; i++ {
		value = value<<8 | uint64(r.data[r.pos])
		r.pos++
	}
	return value, nil
}

func (r *cborReader) readSimple(additional byte) (any, error) {
	switch additional {
	case 20:
		return false, nil
	case 21:
		return true, nil
	case 22, 23:
		return nil, nil
	case 24:
		if r.pos+1 > len(r.data) {
			return nil, fail("COSE 公钥数据截断")
		}
		r.pos++
		return nil, nil
	case 25, 26, 27:
		length := 2
		if additional == 26 {
			length = 4
		} else if additional == 27 {
			length = 8
		}
		if r.pos+length > len(r.data) {
			return nil, fail("COSE 公钥数据截断")
		}
		r.pos += length
		return nil, nil
	default:
		if additional < 20 {
			return nil, nil
		}
		return nil, fail("不支持的 CBOR simple 值")
	}
}

func (r *cborReader) readBytes(length uint64) ([]byte, error) {
	if length > uint64(len(r.data)-r.pos) {
		return nil, fail("COSE 公钥数据截断")
	}
	result := make([]byte, int(length))
	copy(result, r.data[r.pos:r.pos+int(length)])
	r.pos += int(length)
	return result, nil
}

func (r *cborReader) readArray(count uint64, depth int) ([]any, error) {
	if count > maxCBORCollectionSize {
		return nil, fail("CBOR 数组过大")
	}
	list := make([]any, 0, int(count))
	for i := uint64(0); i < count; i++ {
		item, err := r.readItem(depth + 1)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, nil
}

func (r *cborReader) readMap(count uint64, depth int) (map[int64]any, error) {
	if count > maxCBORCollectionSize {
		return nil, fail("CBOR map 过大")
	}
	result := make(map[int64]any, int(count))
	for i := uint64(0); i < count; i++ {
		key, err := r.readItem(depth + 1)
		if err != nil {
			return nil, err
		}
		intKey, ok := key.(int64)
		if !ok {
			return nil, fail("COSE_Key 标签格式非法")
		}
		value, err := r.readItem(depth + 1)
		if err != nil {
			return nil, err
		}
		result[intKey] = value
	}
	return result, nil
}

// ErrVerification 便于 errors.Is 判断校验类错误。
var ErrVerification = errors.New("webauthn verification failed")

func (e *VerificationError) Is(target error) bool {
	return target == ErrVerification
}
