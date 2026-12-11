package identity

// ProviderKey keeps Cognito subjects distinct across application auth pools.
func ProviderKey(provider, pool string) string {
	if provider == "" {
		return "zitadel"
	}
	if provider == "cognito" {
		return provider + ":" + pool
	}
	return provider
}
