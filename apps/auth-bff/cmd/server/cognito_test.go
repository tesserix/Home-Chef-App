package main

import (
	"reflect"
	"testing"
)

func TestCognitoOAuthScopes(t *testing.T) {
	expected := []string{"openid", "profile", "email"}
	if scopes := oauthScopes(); !reflect.DeepEqual(scopes, expected) {
		t.Fatalf("invalid Cognito scopes: %v", scopes)
	}
}
