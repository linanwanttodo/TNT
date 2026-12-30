// 来源：extensions/cli/src/acp/auth.test.ts
package acp

import "testing"

func TestAuthMethods(t *testing.T) {
	if methods := AuthMethodsFor(&ClientCapabilities{}); len(methods) != 0 {
		t.Errorf("expected no methods, got %v", methods)
	}
	if methods := AuthMethodsFor(&ClientCapabilities{Auth: &AuthCapability{Terminal: false}}); len(methods) != 0 {
		t.Errorf("expected no methods, got %v", methods)
	}
	methods := AuthMethodsFor(&ClientCapabilities{Auth: &AuthCapability{Terminal: true}})
	if len(methods) != 1 {
		t.Fatalf("methods = %v, want 1", methods)
	}
	method := methods[0]
	if method.ID != TNTSetupAuthMethodID || method.Type != "terminal" || len(method.Args) != 0 {
		t.Errorf("method = %+v", method)
	}
}
