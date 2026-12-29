package admin

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"websql/internal/config"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/webauthn"
	"websql/internal/store"
)

const (
	bioLoginChallengeKey    = "BIO:CHALLENGE:LOGIN:"
	bioRegisterChallengeKey = "BIO:CHALLENGE:REGISTER:"
	bioDefaultChallengeTTL  = 300
	maxCredentialIDChars    = 1364
	maxClientDataLength     = 4096
	maxAuthenticatorDataLen = 8192
	maxSignatureLength      = 2048
	maxPublicKeyLength      = 4096
)

// bioAssertionDTO WebAuthn 登录断言（navigator.credentials.get 返回结果）。
type bioAssertionDTO struct {
	Id                string `json:"id"`
	RawId             string `json:"rawId"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
	UserHandle        string `json:"userHandle"`
}

// bioRegistrationRequest WebAuthn 注册响应参数（navigator.credentials.create 结果）。
type bioRegistrationRequest struct {
	ClientType        string   `json:"clientType"`
	ChallengeId       string   `json:"challengeId"`
	CredentialId      string   `json:"credentialId"`
	RawId             string   `json:"rawId"`
	ClientDataJSON    string   `json:"clientDataJSON"`
	AuthenticatorData string   `json:"authenticatorData"`
	PublicKey         string   `json:"publicKey"`
	PublicKeyAlg      int      `json:"publicKeyAlgorithm"`
	Transports        []string `json:"transports"`
}

// bioLoginInput 生物识别登录校验入参。
type bioLoginInput struct {
	Key         string
	ClientType  string
	ChallengeId string
	Assertion   *bioAssertionDTO
}

// bioBizError 用户可见的生物识别业务错误（与内部错误区分，返回 code=400）。
type bioBizError struct {
	msg string
}

func (e *bioBizError) Error() string { return e.msg }

func bioErr(msg string) error { return &bioBizError{msg: msg} }

func asBioBizError(err error) (*bioBizError, bool) {
	var biz *bioBizError
	if errors.As(err, &biz) {
		return biz, true
	}
	return nil, false
}

type bioChallengePayload struct {
	ClientType     string `json:"clientType"`
	UserId         string `json:"userId,omitempty"`
	UserHandle     string `json:"userHandle,omitempty"`
	CredentialHash string `json:"credentialHash,omitempty"`
	Challenge      string `json:"challenge"`
	ExpiresAt      int64  `json:"expiresAt"`
}

func bioChallengeTTL() time.Duration {
	ttl := bioDefaultChallengeTTL
	if cfg := config.Get(); cfg != nil && cfg.WebAuthn.ChallengeTTLSeconds > 0 {
		ttl = cfg.WebAuthn.ChallengeTTLSeconds
	}
	return time.Duration(ttl) * time.Second
}

func normalizeBioClientType(clientType string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(clientType))
	switch normalized {
	case "pc", "mobile":
		return normalized, nil
	default:
		return "", bioErr("无效客户端类型")
	}
}

func randomBioToken(byteLength int) (string, error) {
	bytes := make([]byte, byteLength)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func createBioLoginChallenge(r *http.Request, clientType, credentialID string) (map[string]any, error) {
	normalized, err := normalizeBioClientType(clientType)
	if err != nil {
		return nil, err
	}
	credentialHash := ""
	if strings.TrimSpace(credentialID) != "" {
		if hash, hashErr := webauthn.HashCredentialID(credentialID); hashErr == nil {
			credentialHash = hash
		}
		// 本地损坏的凭证提示不阻断 challenge 签发，登录验签阶段会按凭证不存在拒绝
	}
	challenge, err := randomBioToken(24)
	if err != nil {
		return nil, err
	}
	challengeID, err := randomBioToken(16)
	if err != nil {
		return nil, err
	}
	rpID, err := resolveBioRPID(r)
	if err != nil {
		return nil, err
	}
	store.Add(bioLoginChallengeKey+challengeID, bioChallengePayload{
		ClientType:     normalized,
		CredentialHash: credentialHash,
		Challenge:      challenge,
		ExpiresAt:      time.Now().Add(bioChallengeTTL()).Unix(),
	})
	return map[string]any{
		"challenge":   challenge,
		"challengeId": challengeID,
		"rpId":        rpID,
	}, nil
}

func createBioRegisterChallenge(r *http.Request, user *User, clientType string) (map[string]any, error) {
	if user == nil || strings.TrimSpace(user.Id) == "" {
		return nil, bioErr("请先登录")
	}
	normalized, err := normalizeBioClientType(clientType)
	if err != nil {
		return nil, err
	}
	userHandle, err := resolveBioUserHandle(user.Id, normalized)
	if err != nil {
		return nil, err
	}
	challenge, err := randomBioToken(24)
	if err != nil {
		return nil, err
	}
	challengeID, err := randomBioToken(16)
	if err != nil {
		return nil, err
	}
	rpID, err := resolveBioRPID(r)
	if err != nil {
		return nil, err
	}
	store.Add(bioRegisterChallengeKey+challengeID, bioChallengePayload{
		ClientType: normalized,
		UserId:     user.Id,
		UserHandle: userHandle,
		Challenge:  challenge,
		ExpiresAt:  time.Now().Add(bioChallengeTTL()).Unix(),
	})
	userName := user.LoginName
	if strings.TrimSpace(userName) == "" {
		userName = user.Id
	}
	displayName := user.Name
	if strings.TrimSpace(displayName) == "" {
		displayName = userName
	}
	return map[string]any{
		"challenge":   challenge,
		"challengeId": challengeID,
		"rpId":        rpID,
		"userId":      userHandle,
		"userName":    userName,
		"displayName": displayName,
	}, nil
}

func resolveBioUserHandle(userID, clientType string) (string, error) {
	existing, err := getBioCredentialByUserAndClient(userID, clientType)
	if err != nil {
		return "", err
	}
	if existing != nil && strings.TrimSpace(existing.UserHandle) != "" {
		return existing.UserHandle, nil
	}
	return randomBioToken(16)
}

func registerBio(r *http.Request, userID string, req bioRegistrationRequest) error {
	clientType, err := normalizeBioClientType(req.ClientType)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.ChallengeId) == "" {
		return bioErr("生物识别注册已过期，请重试")
	}
	if strings.TrimSpace(req.CredentialId) == "" || strings.TrimSpace(req.RawId) == "" ||
		strings.TrimSpace(req.ClientDataJSON) == "" || strings.TrimSpace(req.AuthenticatorData) == "" ||
		strings.TrimSpace(req.PublicKey) == "" || req.PublicKeyAlg == 0 {
		return bioErr("生物识别注册信息不完整，请重试")
	}
	if err := checkBioMaxLength(req.CredentialId, maxCredentialIDChars, "凭证 ID 过长"); err != nil {
		return err
	}
	if err := checkBioMaxLength(req.RawId, maxCredentialIDChars, "rawId 过长"); err != nil {
		return err
	}
	if err := checkBioMaxLength(req.ClientDataJSON, maxClientDataLength, "clientDataJSON 过长"); err != nil {
		return err
	}
	if err := checkBioMaxLength(req.AuthenticatorData, maxAuthenticatorDataLen, "authenticatorData 过长"); err != nil {
		return err
	}
	if err := checkBioMaxLength(req.PublicKey, maxPublicKeyLength, "公钥过长"); err != nil {
		return err
	}

	var challenge bioChallengePayload
	if !store.Take(bioRegisterChallengeKey+req.ChallengeId, &challenge) {
		return bioErr("生物识别注册已过期，请重试")
	}
	if time.Now().Unix() > challenge.ExpiresAt {
		return bioErr("生物识别注册已过期，请重试")
	}
	if challenge.UserId != userID || challenge.ClientType != clientType ||
		strings.TrimSpace(challenge.Challenge) == "" || strings.TrimSpace(challenge.UserHandle) == "" {
		return bioErr("生物识别注册校验失败，请重试")
	}
	if err := checkBioMaxLength(challenge.UserHandle, 64, "用户标识非法"); err != nil {
		return err
	}

	origin, err := webauthn.ExtractOrigin(req.ClientDataJSON)
	if err != nil {
		log.Printf("WebAuthn 注册校验失败 userId=%s, reason=%v", userID, err)
		return bioErr("生物识别注册校验失败，请重试")
	}
	_, rpID, err := resolveBioOriginContext(r, origin)
	if err != nil {
		return err
	}
	result, err := webauthn.VerifyRegistration(challenge.Challenge, rpID, origin,
		req.CredentialId, req.RawId, req.ClientDataJSON, req.AuthenticatorData,
		req.PublicKey, req.PublicKeyAlg)
	if err != nil {
		log.Printf("WebAuthn 注册校验失败 userId=%s, reason=%v", userID, err)
		return bioErr("生物识别注册校验失败，请重试")
	}

	credentialHash := webauthn.HashCanonicalCredentialID(result.CredentialID)
	bound, err := getBioCredentialByHash(credentialHash)
	if err != nil {
		log.Printf("查询生物识别凭证失败: %v", err)
		return err
	}
	if bound != nil && bound.UserId != userID {
		return bioErr("该生物识别凭证已绑定其他账号")
	}
	if bound != nil && bound.ClientType != clientType {
		return bioErr("该生物识别凭证已绑定其他终端")
	}

	transports := joinBioTransports(req.Transports)
	existing, err := getBioCredentialByUserAndClient(userID, clientType)
	if err != nil {
		log.Printf("查询用户生物识别凭证失败: %v", err)
		return err
	}
	if existing == nil {
		credential := &BioCredential{
			Id:               idgen.RandomStr(),
			UserId:           userID,
			ClientType:       clientType,
			UserHandle:       challenge.UserHandle,
			CredentialId:     result.CredentialID,
			CredentialIdHash: credentialHash,
			PublicKey:        result.PublicKey,
			Algorithm:        result.Algorithm,
			SignCount:        result.SignCount,
			Transports:       transports,
			IsValid:          1,
		}
		if err := insertBioCredential(credential); err != nil {
			log.Printf("保存生物识别凭证失败 userId=%s: %v", userID, err)
			if isBioUniqueConstraintError(err) {
				return bioErr("该生物识别凭证已绑定其他账号或终端")
			}
			return err
		}
		return nil
	}

	existing.UserHandle = challenge.UserHandle
	existing.CredentialId = result.CredentialID
	existing.CredentialIdHash = credentialHash
	existing.PublicKey = result.PublicKey
	existing.Algorithm = result.Algorithm
	existing.SignCount = result.SignCount
	existing.Transports = transports
	existing.IsValid = 1
	affected, err := updateBioCredential(existing)
	if err != nil {
		log.Printf("更新生物识别凭证失败 userId=%s: %v", userID, err)
		if isBioUniqueConstraintError(err) {
			return bioErr("该生物识别凭证已绑定其他账号或终端")
		}
		return err
	}
	if affected != 1 {
		return bioErr("生物识别绑定失败，请重试")
	}
	return nil
}

func verifyBioLogin(r *http.Request, input bioLoginInput) (*BioCredential, error) {
	clientType, err := normalizeBioClientType(input.ClientType)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Key) == "" || strings.TrimSpace(input.ChallengeId) == "" ||
		input.Assertion == nil || strings.TrimSpace(input.Assertion.ClientDataJSON) == "" ||
		strings.TrimSpace(input.Assertion.AuthenticatorData) == "" ||
		strings.TrimSpace(input.Assertion.Signature) == "" {
		return nil, bioErr("生物识别验证信息不完整，请重试")
	}
	if err := checkBioMaxLength(input.Key, maxCredentialIDChars, "凭证 ID 过长"); err != nil {
		return nil, err
	}
	if err := checkBioMaxLength(input.ChallengeId, 128, "challengeId 过长"); err != nil {
		return nil, err
	}
	if err := checkBioMaxLength(input.Assertion.ClientDataJSON, maxClientDataLength, "clientDataJSON 过长"); err != nil {
		return nil, err
	}
	if err := checkBioMaxLength(input.Assertion.AuthenticatorData, maxAuthenticatorDataLen, "authenticatorData 过长"); err != nil {
		return nil, err
	}
	if err := checkBioMaxLength(input.Assertion.Signature, maxSignatureLength, "签名过长"); err != nil {
		return nil, err
	}

	credentialHash, err := webauthn.HashCredentialID(input.Key)
	if err != nil {
		return nil, bioErr("无法获取用户信息")
	}
	credential, err := getBioCredentialByHash(credentialHash)
	if err != nil {
		log.Printf("查询生物识别凭证失败: %v", err)
		return nil, err
	}
	if credential == nil || credential.ClientType != clientType {
		return nil, bioErr("无法获取用户信息")
	}

	var challenge bioChallengePayload
	if !store.Take(bioLoginChallengeKey+input.ChallengeId, &challenge) {
		return nil, bioErr("生物识别验证已过期，请重试")
	}
	if time.Now().Unix() > challenge.ExpiresAt {
		return nil, bioErr("生物识别验证已过期，请重试")
	}
	if challenge.ClientType != clientType ||
		(challenge.CredentialHash != "" && challenge.CredentialHash != credentialHash) {
		return nil, bioErr("生物识别验证失败，请重试")
	}
	userIdentifiedByHint := challenge.CredentialHash != ""

	origin, err := webauthn.ExtractOrigin(input.Assertion.ClientDataJSON)
	if err != nil {
		log.Printf("WebAuthn 登录验签失败 userId=%s, reason=%v", credential.UserId, err)
		return nil, bioErr("生物识别验证失败，请重试")
	}
	_, rpID, err := resolveBioOriginContext(r, origin)
	if err != nil {
		return nil, err
	}
	newSignCount, err := webauthn.VerifyAssertion(challenge.Challenge, rpID, origin,
		credential.PublicKey, credential.Algorithm,
		input.Assertion.ClientDataJSON, input.Assertion.AuthenticatorData, input.Assertion.Signature)
	if err != nil {
		log.Printf("WebAuthn 登录验签失败 userId=%s, reason=%v", credential.UserId, err)
		return nil, bioErr("生物识别验证失败，请重试")
	}
	// W3C 7.2 step 6：未预先识别用户（discoverable）时必须携带 userHandle；携带时须与注册保存值一致
	if err := webauthn.VerifyUserHandle(input.Assertion.UserHandle, credential.UserHandle, !userIdentifiedByHint); err != nil {
		log.Printf("WebAuthn 登录 userHandle 校验失败 userId=%s, reason=%v", credential.UserId, err)
		return nil, bioErr("生物识别验证失败，请重试")
	}
	if (credential.SignCount > 0 || newSignCount > 0) && newSignCount <= credential.SignCount {
		log.Printf("WebAuthn 登录签名计数器未递增 userId=%s stored=%d new=%d",
			credential.UserId, credential.SignCount, newSignCount)
		return nil, bioErr("生物识别验证失败，请重试")
	}
	if newSignCount != credential.SignCount {
		if err := updateBioSignCount(credential.Id, newSignCount); err != nil {
			log.Printf("更新生物识别签名计数器失败 userId=%s: %v", credential.UserId, err)
		}
	}
	return credential, nil
}

func unbindBio(userID, clientType string) error {
	normalized, err := normalizeBioClientType(clientType)
	if err != nil {
		return err
	}
	return disableBioCredential(userID, normalized)
}

func isBioBound(userID, clientType string) (bool, error) {
	normalized, err := normalizeBioClientType(clientType)
	if err != nil {
		return false, err
	}
	credential, err := getBioCredentialByUserAndClient(userID, normalized)
	if err != nil {
		return false, err
	}
	return credential != nil && credential.IsValid == 1, nil
}

func checkBioMaxLength(value string, maxLength int, message string) error {
	if len(value) > maxLength {
		return bioErr(message)
	}
	return nil
}

func joinBioTransports(transports []string) string {
	if len(transports) == 0 {
		return ""
	}
	seen := make(map[string]bool, len(transports))
	items := make([]string, 0, len(transports))
	for _, transport := range transports {
		normalized := strings.ToLower(strings.TrimSpace(transport))
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		items = append(items, normalized)
	}
	joined := strings.Join(items, ",")
	if len(joined) > 128 {
		return joined[:128]
	}
	return joined
}

func isBioUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "constraint failed")
}

func resolveBioAllowedOrigins() map[string]bool {
	allowed := map[string]bool{}
	cfg := config.Get()
	if cfg == nil || strings.TrimSpace(cfg.WebAuthn.AllowedOrigins) == "" {
		return allowed
	}
	for _, item := range strings.Split(cfg.WebAuthn.AllowedOrigins, ",") {
		origin := normalizeBioOrigin(item)
		if origin != "" {
			allowed[origin] = true
		}
	}
	return allowed
}

func normalizeBioOrigin(origin string) string {
	return strings.TrimRight(strings.TrimSpace(origin), "/")
}

func bioRequestOrigin(r *http.Request) string {
	if r == nil {
		return ""
	}
	return normalizeBioOrigin(r.Header.Get("Origin"))
}

func bioOriginHost(origin string) (string, error) {
	parsed, err := url.Parse(origin)
	if err != nil {
		return "", bioErr("生物识别站点来源无效")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", bioErr("生物识别站点来源协议无效")
	}
	host := parsed.Hostname()
	if strings.TrimSpace(host) == "" {
		return "", bioErr("生物识别站点来源无效")
	}
	return host, nil
}

func resolveBioRPID(r *http.Request) (string, error) {
	cfg := config.Get()
	if cfg != nil && strings.TrimSpace(cfg.WebAuthn.RPID) != "" {
		return strings.TrimSpace(cfg.WebAuthn.RPID), nil
	}
	origin := bioRequestOrigin(r)
	if origin == "" {
		return "", bioErr("未获取到请求来源，无法发起生物识别验证")
	}
	return bioOriginHost(origin)
}

func resolveBioOriginContext(r *http.Request, clientDataOrigin string) (string, string, error) {
	normalizedOrigin := normalizeBioOrigin(clientDataOrigin)
	if normalizedOrigin == "" {
		return "", "", bioErr("生物识别站点来源无效")
	}
	requestOrigin := bioRequestOrigin(r)
	allowed := resolveBioAllowedOrigins()
	if len(allowed) > 0 {
		if !allowed[normalizedOrigin] {
			return "", "", bioErr("生物识别站点来源不在允许范围内")
		}
		if requestOrigin != "" && requestOrigin != normalizedOrigin {
			return "", "", bioErr("生物识别站点来源不一致")
		}
	} else if requestOrigin == "" || requestOrigin != normalizedOrigin {
		return "", "", bioErr("生物识别站点来源校验失败")
	}
	host, err := bioOriginHost(normalizedOrigin)
	if err != nil {
		return "", "", err
	}
	cfg := config.Get()
	rpID := host
	if cfg != nil && strings.TrimSpace(cfg.WebAuthn.RPID) != "" {
		rpID = strings.TrimSpace(cfg.WebAuthn.RPID)
	}
	if !strings.EqualFold(host, rpID) &&
		!strings.HasSuffix(strings.ToLower(host), "."+strings.ToLower(rpID)) {
		return "", "", bioErr("生物识别站点来源与 RP ID 不匹配")
	}
	return normalizedOrigin, rpID, nil
}
