package main

import (
	"reflect"
	"testing"
)

func TestCognitoOAuthScopesExcludeProviderSpecificZitadelClaims(t *testing.T) {
	expected := []string{"openid", "profile", "email"}
	if scopes := oauthScopes("pool-client", "cognito"); !reflect.DeepEqual(scopes, expected) {
		t.Fatalf("invalid Cognito scopes: %v", scopes)
	}
	if scopes := oauthScopes("project", "zitadel"); len(scopes) != 4 || scopes[3] != "urn:zitadel:iam:org:project:id:project:aud" {
		t.Fatalf("Zitadel defaults changed: %v", scopes)
	}
}
