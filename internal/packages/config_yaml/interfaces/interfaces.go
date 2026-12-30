// 包仓库/密钥存储/平台客户端接口，以及密钥查找顺序与解析逻辑。
//
// 来源：packages/config-yaml/src/interfaces/index.ts
package interfaces

// Registry 存储包内容。
type Registry interface {
	GetContent(id PackageIdentifier) (string, error)
}

// SecretNamesMap 是 FQSN 到密钥名的映射；Go 的 FQSN 含切片不可作 map key，这里用编码串作 key。
type SecretNamesMap = map[string]string

// SecretStore 是本地密钥存储。
type SecretStore interface {
	// Get 返回 nil 表示不存在（对应 TS 的 undefined）。
	Get(secretName string) (*string, error)
	Set(secretName string, secretValue string) error
}

// PlatformClient 向平台批量解析 FQSN。
type PlatformClient interface {
	ResolveFQSNs(fqsns []FQSN) ([]*SecretResult, error)
}

// PlatformSecretStore 按密钥位置读取密钥。
type PlatformSecretStore interface {
	GetSecretFromSecretLocation(secretLocation SecretLocation) (*string, error)
}

// GetLocationsToLook 返回解析密钥时的查找顺序：
// models add-on（若有 block）→ block → assistant → org → user。
func GetLocationsToLook(
	assistantSlug PackageSlug,
	blockSlug *PackageSlug,
	currentUserSlug string,
	secretName string,
	orgScopeSlug *string,
) []SecretLocation {
	locationsToLook := make([]SecretLocation, 0, 5)
	if blockSlug != nil {
		locationsToLook = append(locationsToLook,
			SecretLocation{
				SecretType: SecretTypeModelsAddOn,
				SecretName: secretName,
				BlockSlug:  blockSlug,
			},
			SecretLocation{
				SecretType:  SecretTypePackage,
				PackageSlug: blockSlug,
				SecretName:  secretName,
			},
		)
	}
	locationsToLook = append(locationsToLook, SecretLocation{
		SecretType:  SecretTypePackage,
		PackageSlug: &assistantSlug,
		SecretName:  secretName,
	})
	if orgScopeSlug != nil {
		locationsToLook = append(locationsToLook, SecretLocation{
			SecretType: SecretTypeOrganization,
			OrgSlug:    *orgScopeSlug,
			SecretName: secretName,
		})
	}
	locationsToLook = append(locationsToLook, SecretLocation{
		SecretType: SecretTypeUser,
		UserSlug:   currentUserSlug,
		SecretName: secretName,
	})
	return locationsToLook
}

// ListAvailableSecrets 汇总所有可用密钥名，并按解析顺序为每个名字选出唯一位置。
func ListAvailableSecrets(
	userSecretNames []string,
	orgSecretNames []string,
	assistantSecretNames []string,
	blockSecretNames []string,
	assistantSlug PackageSlug,
	blockSlug *PackageSlug,
	currentUserSlug string,
	orgScopeSlug *string,
) []SecretLocation {
	// 保持插入顺序去重，与 JS Set 的遍历顺序一致。
	total := len(userSecretNames) + len(orgSecretNames) + len(assistantSecretNames) + len(blockSecretNames)
	seen := make(map[string]struct{}, total)
	allSecretNames := make([]string, 0, total)
	for _, list := range [][]string{userSecretNames, orgSecretNames, assistantSecretNames, blockSecretNames} {
		for _, name := range list {
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				allSecretNames = append(allSecretNames, name)
			}
		}
	}

	contains := func(list []string, target string) bool {
		for _, item := range list {
			if item == target {
				return true
			}
		}
		return false
	}

	secretLocations := make([]SecretLocation, 0, len(allSecretNames))
	for _, secretName := range allSecretNames {
		locationsToLook := GetLocationsToLook(assistantSlug, blockSlug, currentUserSlug, secretName, orgScopeSlug)
		for _, secretLocation := range locationsToLook {
			var secretNamesList []string
			switch secretLocation.SecretType {
			case SecretTypeUser:
				secretNamesList = userSecretNames
			case SecretTypeOrganization:
				secretNamesList = orgSecretNames
			case SecretTypePackage:
				if secretLocation.PackageSlug != nil && PackageSlugsEqual(*secretLocation.PackageSlug, assistantSlug) {
					secretNamesList = assistantSecretNames
				} else if blockSlug != nil && secretLocation.PackageSlug != nil &&
					PackageSlugsEqual(*secretLocation.PackageSlug, *blockSlug) {
					secretNamesList = blockSecretNames
				}
			}
			if contains(secretNamesList, secretLocation.SecretName) {
				secretLocations = append(secretLocations, secretLocation)
				break
			}
		}
	}
	return secretLocations
}

// ResolveFQSN 按查找顺序逐个位置询问平台，返回首个命中的密钥结果。
func ResolveFQSN(
	currentUserSlug string,
	fqsn FQSN,
	platformSecretStore PlatformSecretStore,
	orgScopeSlug *string,
) (SecretResult, error) {
	var assistantSlug PackageSlug
	if len(fqsn.PackageSlugs) > 0 {
		assistantSlug = fqsn.PackageSlugs[0]
	}
	var blockSlug *PackageSlug
	if len(fqsn.PackageSlugs) > 1 {
		second := fqsn.PackageSlugs[1]
		blockSlug = &second
	}
	locationsToLook := GetLocationsToLook(assistantSlug, blockSlug, currentUserSlug, fqsn.SecretName, orgScopeSlug)

	for _, secretLocation := range locationsToLook {
		secret, err := platformSecretStore.GetSecretFromSecretLocation(secretLocation)
		if err != nil {
			return SecretResult{}, err
		}
		if secret != nil && *secret != "" {
			if secretLocation.SecretType == SecretTypeUser {
				// 只有用户密钥的值会回传给客户端。
				return SecretResult{
					Found:          true,
					FQSN:           fqsn,
					SecretLocation: secretLocation,
					Value:          secret,
				}, nil
			}
			if secretLocation.SecretType != SecretTypeNotFound {
				return SecretResult{
					Found:          true,
					FQSN:           fqsn,
					SecretLocation: secretLocation,
				}, nil
			}
		}
	}

	return SecretResult{
		Found: false,
		SecretLocation: SecretLocation{
			SecretName: fqsn.SecretName,
			SecretType: SecretTypeNotFound,
		},
		FQSN: fqsn,
	}, nil
}
