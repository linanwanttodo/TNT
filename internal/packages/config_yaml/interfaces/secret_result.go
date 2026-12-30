// 密钥类型、密钥位置的编码/解码，以及解析密钥后的结果结构。
//
// 来源：packages/config-yaml/src/interfaces/SecretResult.ts
package interfaces

import (
	"fmt"
	"strings"
)

// SecretType 是密钥所在存储的类型。
type SecretType string

const (
	SecretTypeUser         SecretType = "user"
	SecretTypePackage      SecretType = "package"
	SecretTypeOrganization SecretType = "organization"
	SecretTypeNotFound     SecretType = "not_found"
	SecretTypeModelsAddOn  SecretType = "models_add_on"
	SecretTypeLocalEnv     SecretType = "local_env"
	SecretTypeProcessEnv   SecretType = "process_env"
)

// SecretLocation 对应 TS 的 SecretLocation 联合类型，按 SecretType 使用相应字段。
type SecretLocation struct {
	SecretType  SecretType   `json:"secretType"            yaml:"secretType"`
	OrgSlug     string       `json:"orgSlug,omitempty"     yaml:"orgSlug,omitempty"`
	UserSlug    string       `json:"userSlug,omitempty"    yaml:"userSlug,omitempty"`
	PackageSlug *PackageSlug `json:"packageSlug,omitempty" yaml:"packageSlug,omitempty"`
	BlockSlug   *PackageSlug `json:"blockSlug,omitempty"   yaml:"blockSlug,omitempty"`
	SecretName  string       `json:"secretName"            yaml:"secretName"`
}

// EncodeSecretLocation 把密钥位置编码为 "type:path/secretName"。
func EncodeSecretLocation(secretLocation SecretLocation) (string, error) {
	switch secretLocation.SecretType {
	case SecretTypeOrganization:
		return string(SecretTypeOrganization) + ":" + secretLocation.OrgSlug + "/" + secretLocation.SecretName, nil
	case SecretTypeUser:
		return string(SecretTypeUser) + ":" + secretLocation.UserSlug + "/" + secretLocation.SecretName, nil
	case SecretTypePackage:
		if secretLocation.PackageSlug == nil {
			return "", fmt.Errorf("Invalid secret type: %v", secretLocation)
		}
		return string(SecretTypePackage) + ":" + EncodePackageSlug(*secretLocation.PackageSlug) + "/" + secretLocation.SecretName, nil
	case SecretTypeNotFound:
		return string(SecretTypeNotFound) + ":" + secretLocation.SecretName, nil
	case SecretTypeModelsAddOn:
		if secretLocation.BlockSlug == nil {
			return "", fmt.Errorf("Invalid secret type: %v", secretLocation)
		}
		return string(SecretTypeModelsAddOn) + ":" + EncodePackageSlug(*secretLocation.BlockSlug) + "/" + secretLocation.SecretName, nil
	case SecretTypeLocalEnv:
		return string(SecretTypeLocalEnv) + ":" + secretLocation.SecretName, nil
	case SecretTypeProcessEnv:
		return string(SecretTypeProcessEnv) + ":" + secretLocation.SecretName, nil
	default:
		return "", fmt.Errorf("Invalid secret type: %v", secretLocation)
	}
}

// DecodeSecretLocation 解析 "type:path/secretName" 形式的密钥位置。
func DecodeSecretLocation(secretLocation string) (SecretLocation, error) {
	parts := strings.SplitN(secretLocation, ":", 2)
	secretType := parts[0]
	rest := ""
	if len(parts) > 1 {
		rest = parts[1]
	}
	pathParts := strings.Split(rest, "/")
	secretName := pathParts[len(pathParts)-1]
	part := func(i int) string {
		if i < len(pathParts) {
			return pathParts[i]
		}
		return ""
	}

	switch SecretType(secretType) {
	case SecretTypeOrganization:
		return SecretLocation{
			SecretType: SecretTypeOrganization,
			OrgSlug:    part(0),
			SecretName: secretName,
		}, nil
	case SecretTypeUser:
		return SecretLocation{
			SecretType: SecretTypeUser,
			UserSlug:   part(0),
			SecretName: secretName,
		}, nil
	case SecretTypePackage:
		slug := PackageSlug{OwnerSlug: part(0), PackageSlug: part(1)}
		return SecretLocation{
			SecretType:  SecretTypePackage,
			PackageSlug: &slug,
			SecretName:  secretName,
		}, nil
	case SecretTypeNotFound:
		return SecretLocation{SecretType: SecretTypeNotFound, SecretName: secretName}, nil
	case SecretTypeModelsAddOn:
		slug := PackageSlug{OwnerSlug: part(0), PackageSlug: part(1)}
		return SecretLocation{
			SecretType: SecretTypeModelsAddOn,
			BlockSlug:  &slug,
			SecretName: secretName,
		}, nil
	case SecretTypeLocalEnv:
		return SecretLocation{SecretType: SecretTypeLocalEnv, SecretName: secretName}, nil
	case SecretTypeProcessEnv:
		return SecretLocation{SecretType: SecretTypeProcessEnv, SecretName: secretName}, nil
	default:
		return SecretLocation{}, fmt.Errorf("Invalid secret type: %s", secretType)
	}
}

// SecretResult 对应 TS 的 SecretResult 联合类型。
// Value 仅当密钥是用户密钥且找到时有值（对应 "value" in result）。
type SecretResult struct {
	Found          bool           `json:"found"          yaml:"found"`
	SecretLocation SecretLocation `json:"secretLocation" yaml:"secretLocation"`
	Value          *string        `json:"value,omitempty" yaml:"value,omitempty"`
	FQSN           FQSN           `json:"fqsn"           yaml:"fqsn"`
}
