package config

// Social holds the OAuth clients that social login uses for each provider.
// A provider is nil until both its client ID and secret are set.
type Social struct {
	// Google is Google's OAuth client, from GOOGLE_CLIENT_ID,
	// GOOGLE_CLIENT_SECRET, and GOOGLE_REDIRECT_URI.
	Google *OAuthClient
	// GitHub is GitHub's OAuth app, from GITHUB_CLIENT_ID,
	// GITHUB_CLIENT_SECRET, and GITHUB_REDIRECT_URI.
	GitHub *OAuthClient
	// Microsoft is Microsoft's app registration, from MICROSOFT_CLIENT_ID,
	// MICROSOFT_CLIENT_SECRET, and MICROSOFT_REDIRECT_URI.
	Microsoft *OAuthClient
	// MicrosoftTenant is the Microsoft tenant users log in through, from
	// MICROSOFT_TENANT: common for work, school, and personal accounts,
	// organizations, consumers, or one tenant's ID.
	MicrosoftTenant string
}

// An OAuthClient is the client a provider's developer console issued.
type OAuthClient struct {
	ClientID     string
	ClientSecret string
	// RedirectURI is the callback URL registered with the provider. A path,
	// such as /login/google/callback, is relative to the application's URL.
	// Empty means /auth/{provider}/callback.
	RedirectURI string
}

func socialFromEnv(env *Env) Social {
	return Social{
		Google:          oauthClientFromEnv(env, "GOOGLE"),
		GitHub:          oauthClientFromEnv(env, "GITHUB"),
		Microsoft:       oauthClientFromEnv(env, "MICROSOFT"),
		MicrosoftTenant: env.String("MICROSOFT_TENANT", "common"),
	}
}

func oauthClientFromEnv(env *Env, prefix string) *OAuthClient {
	id, hasID := env.Lookup(prefix + "_CLIENT_ID")
	secret, hasSecret := env.Lookup(prefix + "_CLIENT_SECRET")
	if !hasID || !hasSecret {
		return nil
	}

	return &OAuthClient{ClientID: id, ClientSecret: secret, RedirectURI: env.String(prefix+"_REDIRECT_URI", "")}
}
