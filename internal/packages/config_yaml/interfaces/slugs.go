// 包标识与 slug 的编码/解码：package slug、full slug、FQSN 及文件路径标识。
//
// 来源：packages/config-yaml/src/interfaces/slugs.ts
package interfaces

import (
	"fmt"
	"os"
	"strings"
)

// PackageSlug 是 owner/package 两段式包 slug。
type PackageSlug struct {
	OwnerSlug   string `json:"ownerSlug"   yaml:"ownerSlug"`
	PackageSlug string `json:"packageSlug" yaml:"packageSlug"`
}

// FullSlug 是带版本的三段式包 slug。
type FullSlug struct {
	OwnerSlug   string `json:"ownerSlug"   yaml:"ownerSlug"`
	PackageSlug string `json:"packageSlug" yaml:"packageSlug"`
	VersionSlug string `json:"versionSlug" yaml:"versionSlug"`
}

// URIType 区分文件路径标识与 slug 标识。
const (
	URITypeFile = "file"
	URITypeSlug = "slug"
)

// PackageIdentifier 对应 TS 的 PackageIdentifier 联合类型：
// URIType == "file" 时使用 FileURI（及可选 Content），"slug" 时使用 FullSlug。
type PackageIdentifier struct {
	URIType  string   `json:"uriType"            yaml:"uriType"`
	FullSlug FullSlug `json:"fullSlug,omitempty" yaml:"fullSlug,omitempty"`
	FileURI  string   `json:"fileUri,omitempty"  yaml:"fileUri,omitempty"`
	// Content 是预读内容，用于绕过 WSL 下 vscode-remote:// URI 的 fs 读取。
	Content *string `json:"content,omitempty" yaml:"content,omitempty"`
}

// SlugPackageIdentifier 构造 slug 型标识。
func SlugPackageIdentifier(owner, pkg, version string) PackageIdentifier {
	return PackageIdentifier{
		URIType:  URITypeSlug,
		FullSlug: FullSlug{OwnerSlug: owner, PackageSlug: pkg, VersionSlug: version},
	}
}

// FilePackageIdentifier 构造文件型标识。
func FilePackageIdentifier(fileURI string) PackageIdentifier {
	return PackageIdentifier{URIType: URITypeFile, FileURI: fileURI}
}

// PackageIdentifierToDisplayName 返回标识的展示名：文件路径或包名。
func PackageIdentifierToDisplayName(id PackageIdentifier) string {
	switch id.URIType {
	case URITypeFile:
		return id.FileURI
	case URITypeSlug:
		return id.FullSlug.PackageSlug
	}
	return ""
}

func getHomeDirectory() string {
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
		return home
	}
	if profile := strings.TrimSpace(os.Getenv("USERPROFILE")); profile != "" {
		return profile
	}
	return ""
}

// expandLeadingTilde 只替换开头的 ~，避免影响 ../~file 这类相对路径。
func expandLeadingTilde(identifier string) string {
	home := getHomeDirectory()
	if home == "" {
		return identifier
	}
	return home + identifier[1:]
}

// EncodePackageIdentifier 把标识编码为字符串：slug 用 full slug，文件路径原样返回。
func EncodePackageIdentifier(identifier PackageIdentifier) (string, error) {
	switch identifier.URIType {
	case URITypeSlug:
		return EncodeFullSlug(identifier.FullSlug), nil
	case URITypeFile:
		return identifier.FileURI, nil
	default:
		return "", fmt.Errorf("Unknown URI type: %s", identifier.URIType)
	}
}

// DecodePackageIdentifier 把字符串解析成标识：
// 以 . 或 / 开头为文件路径，file:// 前缀去掉协议，~ 开头展开家目录，其余视为 slug。
func DecodePackageIdentifier(identifier string) PackageIdentifier {
	if strings.HasPrefix(identifier, ".") || strings.HasPrefix(identifier, "/") {
		return PackageIdentifier{URIType: URITypeFile, FileURI: identifier}
	}
	if strings.HasPrefix(identifier, "file://") {
		return PackageIdentifier{URIType: URITypeFile, FileURI: identifier[7:]}
	}
	if strings.HasPrefix(identifier, "~") {
		return PackageIdentifier{URIType: URITypeFile, FileURI: expandLeadingTilde(identifier)}
	}
	return PackageIdentifier{URIType: URITypeSlug, FullSlug: DecodeFullSlug(identifier)}
}

// VirtualTags 是伪版本标签。
type VirtualTags string

const (
	// VirtualTagsLatest 表示未指定版本时的默认版本。
	VirtualTagsLatest VirtualTags = "latest"
)

// EncodePackageSlug 编码为 "owner/package"。
func EncodePackageSlug(packageSlug PackageSlug) string {
	return packageSlug.OwnerSlug + "/" + packageSlug.PackageSlug
}

// DecodePackageSlug 从 "owner/package" 解析，缺失段留空（与 TS 解构语义一致）。
func DecodePackageSlug(pkgSlug string) PackageSlug {
	parts := strings.Split(pkgSlug, "/")
	out := PackageSlug{}
	if len(parts) > 0 {
		out.OwnerSlug = parts[0]
	}
	if len(parts) > 1 {
		out.PackageSlug = parts[1]
	}
	return out
}

// EncodeFullSlug 编码为 "owner/package@version"。
func EncodeFullSlug(fullSlug FullSlug) string {
	return fullSlug.OwnerSlug + "/" + fullSlug.PackageSlug + "@" + fullSlug.VersionSlug
}

// PackageSlugsEqual 比较两个包 slug 是否相同。
func PackageSlugsEqual(a, b PackageSlug) bool {
	return a.OwnerSlug == b.OwnerSlug && a.PackageSlug == b.PackageSlug
}

// DecodeFullSlug 按 / 或 @ 切分 full slug，缺省版本回退 latest。
func DecodeFullSlug(fullSlug string) FullSlug {
	parts := strings.FieldsFunc(fullSlug, func(r rune) bool { return r == '/' || r == '@' })
	out := FullSlug{}
	if len(parts) > 0 {
		out.OwnerSlug = parts[0]
	}
	if len(parts) > 1 {
		out.PackageSlug = parts[1]
	}
	if len(parts) > 2 && parts[2] != "" {
		out.VersionSlug = parts[2]
	} else {
		out.VersionSlug = string(VirtualTagsLatest)
	}
	return out
}

// FQSN（Fully Qualified Secret Name）是带包路径的密钥全名。
type FQSN struct {
	PackageSlugs []PackageSlug `json:"packageSlugs" yaml:"packageSlugs"`
	SecretName   string        `json:"secretName"   yaml:"secretName"`
}

// EncodeFQSN 把若干包 slug 与密钥名用 / 拼起来。
func EncodeFQSN(fqsn FQSN) string {
	parts := make([]string, 0, len(fqsn.PackageSlugs)+1)
	for _, slug := range fqsn.PackageSlugs {
		parts = append(parts, EncodePackageSlug(slug))
	}
	parts = append(parts, fqsn.SecretName)
	return strings.Join(parts, "/")
}

// DecodeFQSN 从编码串还原 FQSN；包 slug 必须成对出现。
func DecodeFQSN(fqsn string) (FQSN, error) {
	parts := strings.Split(fqsn, "/")
	secretName := parts[len(parts)-1]
	parts = parts[:len(parts)-1]
	packageSlugs := make([]PackageSlug, 0, len(parts)/2)
	for i := 0; i < len(parts); i += 2 {
		if i+1 >= len(parts) {
			return FQSN{}, fmt.Errorf("Invalid FQSN format: package slug must have two parts")
		}
		packageSlugs = append(packageSlugs, PackageSlug{
			OwnerSlug:   parts[i],
			PackageSlug: parts[i+1],
		})
	}
	return FQSN{PackageSlugs: packageSlugs, SecretName: secretName}, nil
}
