// 本文件根据请求选项与证书生成 HTTP 客户端 / TLS 配置。
//
// 来源：packages/fetch/src/getAgentOptions.ts
package fetch

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

// DefaultTimeoutSeconds 是默认请求超时（2 小时），与 TS 一致。
const DefaultTimeoutSeconds = 7200

// AgentOptions 对应 TS 中 getAgentOptions 返回的字典（字段为 Go 惯用类型）。
type AgentOptions struct {
	CA                 []string
	RejectUnauthorized *bool
	Timeout            int // 毫秒
	SessionTimeout     int // 毫秒
	KeepAlive          bool
	Cert               string
	Key                string
	Passphrase         string
}

// GetAgentOptions 构造 agent 选项：CA 列表、SSL 校验开关、超时、keep-alive 与客户端证书。
func GetAgentOptions(requestOptions *config_types.RequestOptions) (*AgentOptions, error) {
	timeoutSeconds := DefaultTimeoutSeconds
	if requestOptions != nil && requestOptions.Timeout != nil {
		timeoutSeconds = int(*requestOptions.Timeout)
	}
	timeout := timeoutSeconds * 1000

	certsCache := GetCertsCache()
	var caPaths *[]string
	if requestOptions != nil && requestOptions.CABundlePath != nil {
		if len(requestOptions.CABundlePath.List) > 0 {
			paths := requestOptions.CABundlePath.List
			caPaths = &paths
		} else if requestOptions.CABundlePath.Value != "" {
			paths := []string{requestOptions.CABundlePath.Value}
			caPaths = &paths
		}
	}
	ca := certsCache.GetCa(caPaths)

	var verifySsl *bool
	if requestOptions != nil && requestOptions.VerifySsl != nil {
		v := *requestOptions.VerifySsl
		verifySsl = &v
	}
	agentOptions := &AgentOptions{
		CA:                 ca,
		RejectUnauthorized: verifySsl,
		Timeout:            timeout,
		SessionTimeout:     timeout,
		KeepAlive:          true,
	}

	if requestOptions != nil && requestOptions.ClientCertificate != nil {
		clientCert := requestOptions.ClientCertificate
		certContent, err := GetCertificateContent(clientCert.Cert)
		if err != nil {
			return nil, err
		}
		keyContent, err := GetCertificateContent(clientCert.Key)
		if err != nil {
			return nil, err
		}
		agentOptions.Cert = certContent
		agentOptions.Key = keyContent
		if clientCert.Passphrase != nil && *clientCert.Passphrase != "" {
			agentOptions.Passphrase = *clientCert.Passphrase
		}
	}

	if os.Getenv("VERBOSE_FETCH") != "" {
		fmt.Println("Fetch agent options:")
		fmt.Printf("\tTotal CA certs: %d\n", len(ca))
		fixedCount := len(certsCache.FixedCa())
		fmt.Printf("\tGlobal/Root CA certs: %d\n", fixedCount)
		fmt.Printf("\tCustom CA certs: %d\n", len(ca)-fixedCount)
		hasClientCert := "No"
		if requestOptions != nil && requestOptions.ClientCertificate != nil {
			hasClientCert = "Yes"
		}
		fmt.Printf("\tClient certificate: %s\n", hasClientCert)
		if agentOptions.RejectUnauthorized == nil {
			fmt.Println("\trejectUnauthorized/verifySsl: not set (defaults to true)")
		} else {
			fmt.Printf("\trejectUnauthorized/verifySsl: %v\n", *agentOptions.RejectUnauthorized)
		}
	}

	return agentOptions, nil
}
