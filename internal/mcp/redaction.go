package mcp

import (
	"net/url"
	"slices"
	"strings"
)

type sanitizedError struct {
	cause error
	text  string
}

func (e sanitizedError) Error() string { return e.text }
func (e sanitizedError) Unwrap() error { return e.cause }

func sanitizeError(err error, config Config) error {
	if err == nil {
		return nil
	}
	return sanitizedError{cause: err, text: SanitizeText(err.Error(), config)}
}

// SanitizeText removes configured credentials before diagnostics leave the MCP
// boundary. It also covers URL query values repeated in HTTP/client errors.
func SanitizeText(text string, config Config) string {
	return sanitizeSecrets(text, configuredSecrets(config))
}

func sanitizeSecrets(text string, secrets []string) string {
	// Replace long values first so a short value cannot leave a suffix exposed.
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		for _, encoded := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			text = strings.ReplaceAll(text, encoded, "[redacted]")
		}
	}
	return text
}

// credentialName classifies configuration by meaning rather than value length.
// Nonstandard credential fields must be supplied through SensitiveValues.
func credentialName(name string) bool {
	name = strings.ToLower(name)
	for _, suffix := range []string{"password", "passwd", "apikey", "accesskey", "privatekey", "secret", "token"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for i, part := range parts {
		switch part {
		case "secret", "token", "password", "passwd", "pwd", "authorization", "cookie", "credential", "credentials", "apikey", "accesskey", "privatekey", "auth":
			return true
		case "key":
			if len(parts) == 1 || i > 0 && (parts[i-1] == "api" || parts[i-1] == "access" || parts[i-1] == "private") {
				return true
			}
		}
	}
	return false
}

func configuredSecrets(config Config) []string {
	secrets := append(argumentSecrets(config.Args), config.SensitiveValues...)
	for _, values := range []map[string]string{config.Env, config.Headers} {
		for name, value := range values {
			if value != "" && credentialName(name) {
				secrets = append(secrets, value)
			}
		}
	}
	for name, value := range config.Headers {
		if strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "Proxy-Authorization") {
			if _, token, found := strings.Cut(value, " "); found && token != "" {
				secrets = append(secrets, strings.TrimSpace(token))
			}
		}
	}
	if parsed, err := url.Parse(config.URL); err == nil {
		for name, values := range parsed.Query() {
			if credentialName(name) {
				secrets = append(secrets, values...)
			}
		}
		if parsed.User != nil {
			secrets = append(secrets, parsed.User.Username())
			if password, present := parsed.User.Password(); present {
				secrets = append(secrets, password)
			}
		}
	}
	return secrets
}

func schemaContainsCredentials(value any, config Config) bool {
	switch value := value.(type) {
	case string:
		return SanitizeText(value, config) != value
	case map[string]any:
		for key, child := range value {
			if SanitizeText(key, config) != key || schemaContainsCredentials(child, config) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if schemaContainsCredentials(child, config) {
				return true
			}
		}
	}
	return false
}

// Credential-bearing flags are explicit configuration too. Ordinary arguments
// (paths, package names, transport flags) are not treated as passwords.
func argumentSecrets(args []string) []string {
	var secrets []string
	for i, arg := range args {
		flag, value, inline := strings.Cut(arg, "=")
		if !strings.HasPrefix(flag, "-") {
			continue
		}
		if !credentialName(strings.TrimLeft(flag, "-")) {
			continue
		}
		if inline {
			secrets = append(secrets, value)
		} else if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			secrets = append(secrets, args[i+1])
		}
	}
	return secrets
}

func (c Config) Secrets() []string { return configuredSecrets(c) }
