// Package config provides application configuration loaded from environment variables.
package config

import (
	"errors"
	"os"
	"strings"

	"github.com/google/uuid"
)

// Config holds all application configuration settings.
type Config struct {
	Port                       string
	DatabaseURL                string
	JWTSecret                  string
	GitHubClientID             string
	GitHubSecret               string
	GitHubWebhookSecret        string
	LinearWebhookSecret        string
	SlackSigningSecret         string
	DiscordWebhookSecret       string
	NATSURL                    string
	AllowedOrigins             []string
	OAuthCookieSecure          bool
	LogLevel                   string
	AgentVaultURL              string
	AgentVaultToken            string
	AgentVaultProject          string
	AgentVaultAllowedProjectID string
	AgentVaultReceiptMode      string
	AgentVaultRecoveryOrgID    string
	SecretKeys                 string
}

// Load reads configuration from environment variables with sensible defaults.
// It returns an error if required security settings are missing or too weak.
func Load() (*Config, error) {
	jwtSecret := EnvOrDefault("JWT_SECRET", "")
	if len(jwtSecret) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 characters")
	}

	receiptMode := EnvOrDefault("AGENTVAULT_RECEIPT_MODE", "path-v1")
	if receiptMode != "path-v1" && receiptMode != "sha256-v1" {
		return nil, errors.New("invalid AGENTVAULT_RECEIPT_MODE")
	}
	recoveryOrg := strings.TrimSpace(os.Getenv("AGENTVAULT_RECOVERY_ORG_ID"))
	if recoveryOrg != "" {
		for _, id := range []string{recoveryOrg, EnvOrDefault("AGENTVAULT_ALLOWED_PROJECT_ID", "")} {
			parsed, err := uuid.Parse(id)
			if err != nil || parsed.String() != id || parsed == uuid.Nil {
				return nil, errors.New("AgentVault recovery requires canonical organization and project UUIDs")
			}
		}
		if receiptMode != "sha256-v1" || EnvOrDefault("AGENTVAULT_URL", "") == "" || EnvOrDefault("AGENTVAULT_TOKEN", "") == "" {
			return nil, errors.New("AgentVault recovery requires a configured integrity receiver")
		}
	}
	return &Config{
		Port:                       EnvOrDefault("PORT", "8080"),
		DatabaseURL:                EnvOrDefault("DATABASE_URL", "file:./data/dev.db?_journal_mode=WAL"),
		JWTSecret:                  jwtSecret,
		GitHubClientID:             EnvOrDefault("GITHUB_CLIENT_ID", ""),
		GitHubSecret:               EnvOrDefault("GITHUB_CLIENT_SECRET", ""),
		GitHubWebhookSecret:        EnvOrDefault("GITHUB_APP_WEBHOOK_SECRET", ""),
		LinearWebhookSecret:        EnvOrDefault("LINEAR_WEBHOOK_SECRET", ""),
		SlackSigningSecret:         EnvOrDefault("SLACK_SIGNING_SECRET", ""),
		DiscordWebhookSecret:       EnvOrDefault("DISCORD_WEBHOOK_SECRET", ""),
		NATSURL:                    EnvOrDefault("NATS_URL", "nats://localhost:4222"),
		AllowedOrigins:             getOrigins(),
		OAuthCookieSecure:          EnvOrDefault("OAUTH_COOKIE_SECURE", "true") == "true",
		LogLevel:                   EnvOrDefault("LOG_LEVEL", "info"),
		AgentVaultURL:              EnvOrDefault("AGENTVAULT_URL", ""),
		AgentVaultToken:            EnvOrDefault("AGENTVAULT_TOKEN", ""),
		AgentVaultProject:          EnvOrDefault("AGENTVAULT_PROJECT", "dev-plane"),
		AgentVaultAllowedProjectID: EnvOrDefault("AGENTVAULT_ALLOWED_PROJECT_ID", ""),
		AgentVaultReceiptMode:      receiptMode,
		AgentVaultRecoveryOrgID:    recoveryOrg,
		SecretKeys:                 EnvOrDefault("SECRET_ENCRYPTION_KEYS", ""),
	}, nil
}

// EnvOrDefault reads an environment variable, returning the default if unset or empty.
// Trailing slashes are trimmed to normalize URL values.
func EnvOrDefault(key, defaultVal string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultVal
}

func getOrigins() []string {
	v := os.Getenv("ALLOWED_ORIGINS")
	if v == "" {
		return []string{"http://localhost:3000"}
	}
	return strings.Split(v, ",")
}
