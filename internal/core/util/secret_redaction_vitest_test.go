// 凭据脱敏与占位符还原测试。
//
// 来源：core/util/secretRedaction.vitest.ts
package util

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

var testPlaceholderRe = regexp.MustCompile(`\[REDACTED:([a-z0-9_]+):[a-z0-9]+\]`)

func TestSecretRedactionPatterns(t *testing.T) {
	ClearSecretRedactionVault()
	bearer := "abcdefgh" + "12345678"
	openaiKey := "sk-" + "1234567890abcdef"
	githubToken := "ghp_" + "1234567890abcdefghij"
	awsKey := "AKIA" + "1234567890ABCDEF"
	jwt := "eyJ" + "abcdefghij." + "abcdefghij." + "abcdefghij"
	password := "hunter2"
	privateKey := "-----BEGIN " + "PRIVATE KEY-----\n" + "MIIEpAIBAAKCAQEA" + "\n-----END " + "PRIVATE KEY-----"
	text := strings.Join([]string{
		"Bearer " + bearer,
		"Authorization: Basic " + "dXNlcjpwYXNz" + "d29yZA==",
		"OPENAI_API_KEY=" + openaiKey,
		"token=" + githubToken,
		"key " + awsKey,
		"jwt " + jwt,
		"postgres://user:" + password + "@db.example.com/app",
		privateKey,
	}, "\n")

	result := RedactSecretsForModel(text, map[string]string{})
	for _, secret := range []string{bearer, openaiKey, githubToken, awsKey, jwt, password, "MIIEpAIBAAKCAQEA"} {
		if strings.Contains(result.Text, secret) {
			t.Errorf("result still contains secret %q:\n%s", secret, result.Text)
		}
	}
	for _, expected := range []string{
		"Bearer [REDACTED:bearer_token:",
		"Basic [REDACTED:basic_auth:",
		"OPENAI_API_KEY=[REDACTED:api_key:",
		"token=[REDACTED:github_token:",
		"key [REDACTED:aws_access_key:",
		"jwt [REDACTED:jwt:",
		"postgres://user:[REDACTED:url_password:",
		"[REDACTED:private_key:",
	} {
		if !strings.Contains(result.Text, expected) {
			t.Errorf("result missing %q:\n%s", expected, result.Text)
		}
	}
	types := make([]string, len(result.Hits))
	for i, hit := range result.Hits {
		types[i] = hit.Type
	}
	sort.Strings(types)
	wantTypes := []string{"api_key", "aws_access_key", "basic_auth", "bearer_token", "github_token", "jwt", "private_key", "url_password"}
	sort.Strings(wantTypes)
	if strings.Join(types, ",") != strings.Join(wantTypes, ",") {
		t.Errorf("hit types = %v, want %v", types, wantTypes)
	}
}

func TestSecretRedactionEnvAssignmentsQuotedAndYAML(t *testing.T) {
	ClearSecretRedactionVault()
	plain := "plain-secret-value"
	quoted := "two words secret"
	jsonValue := "json-secret-value"
	yamlValue := "yaml-secret-value"
	queryValue := "query-secret"
	text := strings.Join([]string{
		"OPENAI_API_KEY=" + plain,
		`DATABASE_PASSWORD="` + quoted + `"`,
		`{"apiKey": "` + jsonValue + `"}`,
		"client_secret: " + yamlValue,
		"https://example.com/callback?access_token=" + queryValue,
	}, "\n")
	result := RedactSecretsForModel(text, map[string]string{})
	for _, secret := range []string{plain, quoted, jsonValue, yamlValue, queryValue} {
		if strings.Contains(result.Text, secret) {
			t.Errorf("result still contains %q:\n%s", secret, result.Text)
		}
	}
	for _, expected := range []string{
		"OPENAI_API_KEY=[REDACTED:env_secret:",
		`DATABASE_PASSWORD="[REDACTED:env_secret:`,
		`"apiKey": "[REDACTED:key_value_secret:`,
		"client_secret: [REDACTED:yaml_secret:",
		"?access_token=[REDACTED:query_secret:",
	} {
		if !strings.Contains(result.Text, expected) {
			t.Errorf("result missing %q:\n%s", expected, result.Text)
		}
	}
}

func TestSecretRedactionEnvValue(t *testing.T) {
	ClearSecretRedactionVault()
	secret := "super-custom" + "-secret"
	result := RedactSecretsForModel("echo output: "+secret, map[string]string{"MY_CUSTOM_TOKEN": secret})
	matched, _ := regexp.MatchString(`^echo output: \[REDACTED:env_value:[a-z0-9]+\]$`, result.Text)
	if !matched {
		t.Errorf("result = %q", result.Text)
	}
}

func TestSecretRedactionLeavesSourceAndProseReadable(t *testing.T) {
	ClearSecretRedactionVault()
	source := strings.Join([]string{
		"const token = request.token;",
		`export const MAGIC_TOKEN = "defined-in-ts";`,
		`src/a.ts:1:export const MAGIC_TOKEN = "defined-in-ts";`,
		`+export const OTHER_TOKEN = "defined-in-diff";`,
		"password = req.body.password;",
		"function tokenize(input: string) { return input.split(' '); }",
		"const authToken = await getToken();",
		"The token is required for authentication.",
		"API_KEY=$MY_API_KEY",
		"const password = process.env.PASSWORD;",
	}, "\n")
	if got := RedactSecretsForModel(source, map[string]string{}).Text; got != source {
		t.Errorf("source changed:\n%s\nwant:\n%s", got, source)
	}
}

func TestSecretRedactionReusesPlaceholderAndKeepsExisting(t *testing.T) {
	ClearSecretRedactionVault()
	secret := "sk-" + "testkey" + "12345678"
	first := RedactSecretsForModel(secret+" and again "+secret, map[string]string{})
	placeholders := testPlaceholderRe.FindAllString(first.Text, -1)
	if len(placeholders) != 2 || placeholders[0] != placeholders[1] {
		t.Fatalf("placeholders = %v", placeholders)
	}
	second := RedactSecretsForModel("already "+placeholders[0]+" and "+secret, map[string]string{})
	want := "already " + placeholders[0] + " and " + placeholders[0]
	if second.Text != want {
		t.Errorf("second text = %q, want %q", second.Text, want)
	}
	if len(second.Hits) != 1 || second.Hits[0].Type != "api_key" || second.Hits[0].Count != 1 {
		t.Errorf("second hits = %+v", second.Hits)
	}
}

func TestSecretRedactionCanBeDisabledAndExtended(t *testing.T) {
	ClearSecretRedactionVault()
	if !IsSecretRedactionEnabled(map[string]string{}) {
		t.Error("enabled default = false")
	}
	if IsSecretRedactionEnabled(map[string]string{"TNT_REDACT_SECRETS": "0"}) {
		t.Error("disabled by 0 = true")
	}
	secret := "sk-" + "testkey" + "12345678"
	if got := RedactSecretsForModel(secret, map[string]string{"TNT_REDACT_SECRETS": "off"}).Text; got != secret {
		t.Errorf("disabled result = %q", got)
	}
	envValue := "top-" + "secret-value"
	yamlValue := "custom-" + "secret-value"
	extended := RedactSecretsForModel(
		"MY_SPECIAL="+envValue+"\ncustom_field: "+yamlValue,
		map[string]string{"TNT_REDACT_SECRET_KEYS": "MY_SPECIAL,custom_field"},
	)
	if strings.Contains(extended.Text, envValue) || strings.Contains(extended.Text, yamlValue) {
		t.Errorf("extended redaction left secret: %s", extended.Text)
	}
}

func TestSecretRedactionPrefixedLines(t *testing.T) {
	ClearSecretRedactionVault()
	plain := "plain-" + "secret-value"
	quoted := "search-" + "secret-value"
	yaml := "yaml-" + "secret-value"
	text := strings.Join([]string{
		"12\tOPENAI_API_KEY=" + plain,
		`src/config.ts:42:const apiKey = "` + quoted + `";`,
		"+client_secret: " + yaml,
	}, "\n")
	result := RedactSecretsForModel(text, map[string]string{})
	for _, secret := range []string{plain, quoted, yaml} {
		if strings.Contains(result.Text, secret) {
			t.Errorf("prefixed line left %q:\n%s", secret, result.Text)
		}
	}
	for _, expected := range []string{
		"12\tOPENAI_API_KEY=[REDACTED:env_secret:",
		`const apiKey = "[REDACTED:key_value_secret:`,
		"+client_secret: [REDACTED:yaml_secret:",
	} {
		if !strings.Contains(result.Text, expected) {
			t.Errorf("result missing %q:\n%s", expected, result.Text)
		}
	}
}

func TestRestoreRedactedSecretsNested(t *testing.T) {
	ClearSecretRedactionVault()
	secret := "restored-" + "secret-value"
	other := "another-" + "secret-value"
	original := "API_KEY=" + secret + "\ntoken=\"" + other + "\""
	redacted := RedactSecretsForModel(original, map[string]string{})
	if strings.Contains(redacted.Text, secret) || strings.Contains(redacted.Text, other) {
		t.Fatalf("redaction left secrets: %s", redacted.Text)
	}
	restored := RestoreRedactedSecrets(map[string]any{
		"content": redacted.Text,
		"edits": []any{
			map[string]any{"old_string": redacted.Text, "new_string": "keep"},
		},
		"unknown": "[REDACTED:api_key:missing]",
	}).(map[string]any)
	if restored["content"] != original {
		t.Errorf("restored content = %v, want %q", restored["content"], original)
	}
	edit := restored["edits"].([]any)[0].(map[string]any)
	if edit["old_string"] != original {
		t.Errorf("restored old_string = %v", edit["old_string"])
	}
	if restored["unknown"] != "[REDACTED:api_key:missing]" {
		t.Errorf("unknown placeholder changed: %v", restored["unknown"])
	}
}

func TestRedactToolResultForModelLogsOnlyTypes(t *testing.T) {
	ClearSecretRedactionVault()
	secret := "sk-" + "testkey" + "12345678"
	output := RedactToolResultForModel("Authorization: "+secret, "Bash")
	if !strings.Contains(output, "[REDACTED:api_key:") {
		t.Errorf("output = %q", output)
	}
	if strings.Contains(output, secret) {
		t.Errorf("output leaked secret: %q", output)
	}
}

func TestRestoreRedactedSecretsForWriteRefusesUnknownPlaceholder(t *testing.T) {
	ClearSecretRedactionVault()
	secret := "sk-" + "testkey" + "1234567890"
	redacted := RedactSecretsForModel("API_KEY="+secret, map[string]string{})
	if HasUnknownSecretPlaceholder(redacted.Text) {
		t.Error("known placeholder reported unknown")
	}
	restored, err := RestoreRedactedSecretsForWrite(redacted.Text)
	if err != nil {
		t.Fatalf("RestoreRedactedSecretsForWrite error: %v", err)
	}
	if restored != "API_KEY="+secret {
		t.Errorf("restored = %v", restored)
	}

	unknown := "[REDACTED:api_key:missing]"
	if !HasUnknownSecretPlaceholder(unknown) {
		t.Error("unknown placeholder not detected")
	}
	if _, err := RestoreRedactedSecretsForWrite(map[string]any{"content": unknown}); err == nil {
		t.Error("expected error for unknown placeholder")
	} else if !strings.Contains(strings.ToLower(err.Error()), "redacted secret placeholder") {
		t.Errorf("error = %v", err)
	}
}
