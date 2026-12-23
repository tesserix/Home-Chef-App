package cognito

import "testing"

func TestMobileProvider(t *testing.T) {
	for _, tc := range []struct {
		provider      string
		android, want bool
	}{
		{"Google", true, true}, {"Google", false, true}, {"SignInWithApple", false, true}, {"SignInWithApple", true, false}, {"COGNITO", false, false},
	} {
		identities := []any{map[string]any{"providerName": tc.provider}}
		if allowedProvider(identities, tc.android) != tc.want {
			t.Errorf("provider %s android %v", tc.provider, tc.android)
		}
	}
	for _, v := range []any{nil, []any{}, []any{"Google"}, []any{map[string]any{"providerName": "Google"}, map[string]any{"providerName": "SignInWithApple"}}} {
		if allowedProvider(v, true) {
			t.Error("accepted missing or ambiguous provider")
		}
	}
}
