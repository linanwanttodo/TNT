// 本文件：多账号凭证存储（一个提供商多条凭证、切换与元数据导出导入）。
// 用途：管理同一 provider 的多个登录账号或 API Key 记录，导出导入只携带非敏感元数据。
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// CredentialsFile 是凭证存储文件名（位于全局目录下）。
const CredentialsFile = "credentials.json"

// 凭证类型。
const (
	CredentialTypeOAuth  = "oauth"
	CredentialTypeAPIKey = "api_key"
)

// Credential 是凭证存储里的一条记录。
type Credential struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	Label        string `json:"label,omitempty"`
	Type         string `json:"type"`
	AccountID    string `json:"accountId,omitempty"`
	Email        string `json:"email,omitempty"`
	OrgID        string `json:"orgId,omitempty"`
	Server       string `json:"server,omitempty"`
	ExpiresAt    int64  `json:"expiresAt,omitempty"`
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	APIKey       string `json:"apiKey,omitempty"`
	Active       bool   `json:"active,omitempty"`
}

// CredentialMetadata 是脱敏后的凭证元数据，导出与导入都只包含这些字段。
type CredentialMetadata struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Label     string `json:"label,omitempty"`
	Type      string `json:"type"`
	AccountID string `json:"accountId,omitempty"`
	Email     string `json:"email,omitempty"`
	OrgID     string `json:"orgId,omitempty"`
	Server    string `json:"server,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Active    bool   `json:"active,omitempty"`
}

type credentialDocument struct {
	Version     int          `json:"version"`
	Credentials []Credential `json:"credentials"`
}

// CredentialStore 是内存中的全部凭证。
type CredentialStore struct {
	Credentials []Credential
}

// CredentialsPath 返回凭证存储文件路径。
func CredentialsPath(home string) string {
	return filepath.Join(continueHome(home), CredentialsFile)
}

// LoadCredentials 读取凭证存储；文件不存在时返回空存储。
func LoadCredentials(home string) (*CredentialStore, error) {
	raw, err := os.ReadFile(CredentialsPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return &CredentialStore{}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc credentialDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return &CredentialStore{Credentials: doc.Credentials}, nil
}

// Save 原子写入凭证存储，并把权限收紧到仅属主可读。
func (s *CredentialStore) Save(home string) error {
	file := CredentialsPath(home)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	doc := credentialDocument{Version: 1, Credentials: s.Credentials}
	if doc.Credentials == nil {
		doc.Credentials = []Credential{}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomically(file, string(data)); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(file, 0o600)
	}
	return nil
}

func newCredentialID(provider string) string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return strings.ToLower(provider) + "-" + strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return strings.ToLower(provider) + "-" + hex.EncodeToString(buf[:])
}

func (s *CredentialStore) providerHasActive(provider string) bool {
	for _, c := range s.Credentials {
		if c.Provider == provider && c.Active {
			return true
		}
	}
	return false
}

func (s *CredentialStore) deactivate(provider string) {
	for i := range s.Credentials {
		if s.Credentials[i].Provider == provider {
			s.Credentials[i].Active = false
		}
	}
}

// Add 添加一条凭证；首个凭证或显式 Active 的凭证会成为该 provider 的当前账号。
func (s *CredentialStore) Add(cred Credential) (Credential, error) {
	cred.Provider = strings.TrimSpace(cred.Provider)
	if cred.Provider == "" {
		return Credential{}, errors.New("provider 不能为空")
	}
	if cred.Type == "" {
		if cred.APIKey != "" {
			cred.Type = CredentialTypeAPIKey
		} else {
			cred.Type = CredentialTypeOAuth
		}
	}
	if cred.ID == "" {
		cred.ID = newCredentialID(cred.Provider)
	}
	for _, c := range s.Credentials {
		if c.ID == cred.ID {
			return Credential{}, errors.New("凭证 id 已存在: " + cred.ID)
		}
	}
	if cred.Active || !s.providerHasActive(cred.Provider) {
		s.deactivate(cred.Provider)
		cred.Active = true
	}
	s.Credentials = append(s.Credentials, cred)
	return cred, nil
}

// Switch 切换指定 provider 的当前凭证。
func (s *CredentialStore) Switch(provider, id string) error {
	found := false
	for _, c := range s.Credentials {
		if c.ID == id && c.Provider == provider {
			found = true
			break
		}
	}
	if !found {
		return errors.New("未找到凭证: " + id)
	}
	s.deactivate(provider)
	for i := range s.Credentials {
		if s.Credentials[i].ID == id {
			s.Credentials[i].Active = true
		}
	}
	return nil
}

// Remove 删除凭证；若删除的是当前账号，则把该 provider 剩余的第一条设为当前。
func (s *CredentialStore) Remove(id string) error {
	index := -1
	for i, c := range s.Credentials {
		if c.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return errors.New("未找到凭证: " + id)
	}
	removed := s.Credentials[index]
	s.Credentials = append(s.Credentials[:index], s.Credentials[index+1:]...)
	if removed.Active {
		for i := range s.Credentials {
			if s.Credentials[i].Provider == removed.Provider {
				s.Credentials[i].Active = true
				break
			}
		}
	}
	return nil
}

// Active 返回 provider 当前的凭证；provider 为空时返回任意一条当前凭证。
func (s *CredentialStore) Active(provider string) *Credential {
	for i := range s.Credentials {
		c := &s.Credentials[i]
		if !c.Active {
			continue
		}
		if provider == "" || c.Provider == provider {
			return c
		}
	}
	return nil
}

// List 返回凭证列表；provider 非空时只返回该 provider 的记录。
func (s *CredentialStore) List(provider string) []Credential {
	out := make([]Credential, 0, len(s.Credentials))
	for _, c := range s.Credentials {
		if provider == "" || c.Provider == provider {
			out = append(out, c)
		}
	}
	return out
}

// Metadata 去掉凭证里的敏感字段。
func (c Credential) Metadata() CredentialMetadata {
	return CredentialMetadata{
		ID:        c.ID,
		Provider:  c.Provider,
		Label:     c.Label,
		Type:      c.Type,
		AccountID: c.AccountID,
		Email:     c.Email,
		OrgID:     c.OrgID,
		Server:    c.Server,
		ExpiresAt: c.ExpiresAt,
		Active:    c.Active,
	}
}

// Export 导出脱敏元数据；provider 非空时只导出该 provider。导出内容不含明文也不含加密密钥。
func (s *CredentialStore) Export(provider string) []CredentialMetadata {
	out := make([]CredentialMetadata, 0, len(s.Credentials))
	for _, c := range s.Credentials {
		if provider != "" && c.Provider != provider {
			continue
		}
		out = append(out, c.Metadata())
	}
	return out
}

// Import 导入脱敏元数据：按 id 去重，绝不覆盖既有凭证，也不改变目标端已有账号的当前选择。
// 返回新增数量与被跳过的重复数量。
func (s *CredentialStore) Import(entries []CredentialMetadata) (added, skipped int) {
	existing := make(map[string]struct{}, len(s.Credentials))
	for _, c := range s.Credentials {
		existing[c.ID] = struct{}{}
	}
	for _, entry := range entries {
		if entry.ID == "" || entry.Provider == "" {
			skipped++
			continue
		}
		if _, dup := existing[entry.ID]; dup {
			skipped++
			continue
		}
		cred := Credential{
			ID:        entry.ID,
			Provider:  entry.Provider,
			Label:     entry.Label,
			Type:      entry.Type,
			AccountID: entry.AccountID,
			Email:     entry.Email,
			OrgID:     entry.OrgID,
			Server:    entry.Server,
			ExpiresAt: entry.ExpiresAt,
		}
		if cred.Type == "" {
			cred.Type = CredentialTypeOAuth
		}
		// 目标端已有该 provider 的当前账号时，保留目标端的选择。
		if entry.Active && !s.providerHasActive(cred.Provider) {
			cred.Active = true
		}
		existing[cred.ID] = struct{}{}
		s.Credentials = append(s.Credentials, cred)
		added++
	}
	return added, skipped
}
