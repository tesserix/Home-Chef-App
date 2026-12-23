package identity

// ProviderKey keeps Cognito subjects distinct across application auth pools.
func ProviderKey(pool string) string { return "cognito:" + pool }
