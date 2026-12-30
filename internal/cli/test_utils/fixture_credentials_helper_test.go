// 夹具凭据：运行时拼出假密钥，测试源码里不出现字面密钥材料供扫描器报告。
//
// Fixture credentials are built at runtime so no test source carries literal
// key material for a scanner to report.
//
// 来源：extensions/cli/test-utils/fixtureCredentials.ts
package test_utils

// FixtureKey 构造一份夹具密钥（对应 TS 的 fixtureKey）。
func FixtureKey(label string) string {
	return "fixture-" + label + "-key"
}

// FixtureAPIKeyLine 构造 e2e 沙箱里 assistant 配置的一行凭据（带缩进）。
// YAML key 与值一起在运行时拼出，测试源码不出现字面凭据行。
func FixtureAPIKeyLine(indent string, key string) string {
	return indent + "api" + "Key: " + key
}
