package resources

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxContainerMessageBytes         = 512
	containerMessageTruncationSuffix = "... [truncated]"
	redactedPlaceholder              = "[REDACTED]"

	// sensitiveKeyPattern matches secret-bearing key names in snake_case, kebab-case,
	// camelCase, and prefixed forms (e.g. DB_PASSWORD, PGPASSWORD, dbPassword,
	// AWS_SECRET_ACCESS_KEY, SECRET_KEY, DB_PASS, x-api-key, AccountKey, sessionToken).
	// "pwd" and "pass" need a separator before a prefix so that words like "bypass" do not match.
	sensitiveKeyPattern = `(?:[a-z0-9_.-]*(?:password|passwd|passphrase|secret[-_]?access[-_]?key|secret[-_]?key|client[-_]?secret|private[-_]?key|account[-_]?key|api[-_]?key|secret|token)|(?:[a-z0-9_.-]*[_.-])?(?:pwd|pass))`

	// assignmentPattern matches ":", "=", "==", ":=" and "=>".
	assignmentPattern = `\s*[:=]+>?\s*`

	// quotedValuePattern matches an escaped double-quoted, double-quoted or single-quoted string.
	// A string cut off before its closing quote matches to the end of the message, so that a
	// partial value is never mistaken for an unquoted one.
	quotedValuePattern = `\\"(?:\\{4}|\\{3}"|\\\\|\\[^"\\]|[^"\\])*(?:\\"|"|\\*$)` +
		`|"(?:\\(?s:.)|[^"\\])*(?:"|\\?$)` +
		`|'(?:\\(?s:.)|''|[^'\\])*(?:'|\\?$)`

	// arrayValuePattern matches a bracketed list, ignoring brackets inside quoted elements.
	arrayValuePattern = `\[(?:` + quotedValuePattern + `|[^\]"'])*(?:\]|$)`

	quotableKeyPattern = `(?:` + sensitiveKeyPattern + `|[a-z0-9_.-]*authorization)`

	// nestedKeysPattern matches sensitive keys that directly precede a value, as in
	// "secret: {password: value}". Treating them as part of the outer value stops the inner key
	// from being masked in place of its value.
	nestedKeysPattern = `(?:[\[{\s]*(?:` + quotableKeyPattern + `|\\?["']` + quotableKeyPattern + `\\?["'])` +
		assignmentPattern + `)*`
)

var (
	pemClosedPattern = regexp.MustCompile(
		`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`,
	)
	pemUnclosedPattern = regexp.MustCompile(
		`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*$`,
	)
	pemHeadlessPattern = regexp.MustCompile(
		`(?s)^.*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`,
	)
	// Captures the header name, then either "server message:", which container registries put before
	// a diagnostic, or a known scheme if present and the credential. The credential is
	// one word, with any parameters, after a known scheme and the rest of the line otherwise.
	authHeaderPattern = regexp.MustCompile(
		`(?i)(authorization` + assignmentPattern + `[\["'\\]*)(?:(server message:)|((?:bearer|basic|token)\s+)(\S*[^\s,](?:,[ \t]*[a-z_-]+=(?:"[^"]*"|[^\s,])*)*)|([^\r\n]+))`,
	)
	standaloneAuthPattern = regexp.MustCompile(
		`(?i)\b((?:bearer|basic)\s+)([A-Za-z0-9._~+/=-]{8,})`,
	)
	jwtPattern = regexp.MustCompile(
		`\beyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b`,
	)
	// Stops at a double quote, which is never valid in a URL, so that an "@" in a later JSON field
	// is not taken for the end of the credentials.
	urlPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s"]+)`)
	// Requires more digits than a port number, so that a host named "sha256" is not a digest.
	imageDigestPattern   = regexp.MustCompile(`@sha256:[a-fA-F0-9]{6,}[^@]*$`)
	providerTokenPattern = regexp.MustCompile(
		`\b(?:A[KS]IA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9_]{16,}|github_pat_[A-Za-z0-9_]{16,}|glpat-[A-Za-z0-9_.-]{16,}|sk-(?:proj-)?[A-Za-z0-9_-]{16,}|xox[baprs]-[A-Za-z0-9-]{10,})\b`,
	)
	// Matches --key value and -key value on one line. A value starting with "--" is the next flag,
	// and one starting with an operator is left for keyValuePattern.
	flagPattern = regexp.MustCompile(
		`(?i)((?:^|[\s"'\[(,=])-{1,2}` + sensitiveKeyPattern + `[ \t]+)(` + nestedKeysPattern +
			`(?:` + quotedValuePattern + `|-?[^\s:=-]\S*))`,
	)
	// Matches a flag and its value as adjacent strings, such as ["--key", "value"].
	flagArgumentPattern = regexp.MustCompile(
		`(?i)(["']-{1,2}` + sensitiveKeyPattern + `\\?["']\s*,?\s*)(` + quotedValuePattern + `)`,
	)
	// Matches a flag and its value in one string, such as "--key=value with spaces".
	doubleQuotedFlagPattern = regexp.MustCompile(
		`(?i)("-{1,2}` + sensitiveKeyPattern + `=)([^"'\\](?:\\(?s:.)|[^"\\])*)`,
	)
	singleQuotedFlagPattern = regexp.MustCompile(
		`(?i)('-{1,2}` + sensitiveKeyPattern + `=)([^"'\\](?:\\(?s:.)|[^'\\])*)`,
	)
	// Matches pairs with a quoted key, such as "key": "value", \"key\":\"value\" and "key": 123.
	quotedKeyPattern = regexp.MustCompile(
		`(?i)(\\?["']` + quotableKeyPattern + `\\?["']` + assignmentPattern + `)(` + nestedKeysPattern +
			`(?:` + quotedValuePattern + `|` + arrayValuePattern + `|[^\s,;}\]]+))`,
	)
	// Matches pairs with an unquoted key, such as key=value and key: "value".
	keyValuePattern = regexp.MustCompile(
		`(?i)\b(` + sensitiveKeyPattern + `)(` + assignmentPattern + `)(` + nestedKeysPattern +
			`(?:\[REDACTED\]\S*|` + quotedValuePattern + `|` + arrayValuePattern + `[^\s,;]*|\S+))`,
	)

	// diagnosticAllowlist lists common non-secret words that follow standalone
	// "Basic"/"Bearer" or colon-separated "token:"/"secret:"/"password:" in standard Kubernetes
	// and container-registry error messages.
	diagnosticAllowlist = map[string]struct{}{
		"auth":           {},
		"authentication": {},
		"authorization":  {},
		"context":        {},
		"credentials":    {},
		"denied":         {},
		"dial":           {},
		"eof":            {},
		"empty":          {},
		"error":          {},
		"expired":        {},
		"failed":         {},
		"get":            {},
		"head":           {},
		"invalid":        {},
		"missing":        {},
		"no":             {},
		"none":           {},
		"not":            {},
		"post":           {},
		"put":            {},
		"refused":        {},
		"required":       {},
		"timeout":        {},
		"unavailable":    {},
		"unexpected":     {},
		"unknown":        {},
	}

	// flagProseWords lists words that follow a flag name in usage and validation messages.
	flagProseWords = map[string]struct{}{
		"and":      {},
		"cannot":   {},
		"flag":     {},
		"has":      {},
		"invalid":  {},
		"is":       {},
		"missing":  {},
		"must":     {},
		"not":      {},
		"option":   {},
		"or":       {},
		"required": {},
		"requires": {},
		"string":   {},
		"value":    {},
		"was":      {},
	}
)

// sanitiseContainerMessage redacts secret-like patterns from a workload-controlled
// container message and truncates the result to maxContainerMessageBytes on a valid
// UTF-8 rune boundary.
func sanitiseContainerMessage(message string) string {
	if message == "" {
		return ""
	}

	s := pemClosedPattern.ReplaceAllString(message, redactedPlaceholder)
	s = pemUnclosedPattern.ReplaceAllString(s, redactedPlaceholder)
	s = pemHeadlessPattern.ReplaceAllString(s, redactedPlaceholder)
	s = redactAuthHeaders(s)
	s = redactUnlessAllowed(standaloneAuthPattern, diagnosticAllowlist, s)
	s = jwtPattern.ReplaceAllString(s, redactedPlaceholder)
	s = redactURLCredentials(s)
	s = providerTokenPattern.ReplaceAllString(s, redactedPlaceholder)
	s = redactUnlessAllowed(flagPattern, flagProseWords, s)
	s = redactValues(flagArgumentPattern, s)
	s = redactValues(doubleQuotedFlagPattern, s)
	s = redactValues(singleQuotedFlagPattern, s)
	s = redactValues(quotedKeyPattern, s)
	s = redactKeyValues(s)

	return truncateUTF8(s, maxContainerMessageBytes, containerMessageTruncationSuffix)
}

func redactAuthHeaders(s string) string {
	return authHeaderPattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := authHeaderPattern.FindStringSubmatch(match)
		if parts == nil {
			return redactedPlaceholder
		}
		header, serverMessage, scheme := parts[1], parts[2], parts[3]
		if serverMessage != "" {
			return match
		}
		return header + scheme + redactedPlaceholder
	})
}

func redactURLCredentials(s string) string {
	return urlPattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := urlPattern.FindStringSubmatch(match)
		if parts == nil {
			return redactedPlaceholder
		}
		scheme, rest := parts[1], parts[2]
		digest := imageDigestPattern.FindString(rest)
		rest = strings.TrimSuffix(rest, digest)
		// Passwords can contain an unescaped "@", so the last one ends the credentials.
		at := strings.LastIndex(rest, "@")
		if at < 0 {
			return match
		}
		return scheme + redactedPlaceholder + rest[at:] + digest
	})
}

// redactValues masks the second group of pattern and keeps the first.
func redactValues(pattern *regexp.Regexp, s string) string {
	return redactUnlessAllowed(pattern, nil, s)
}

// redactUnlessAllowed masks the second group of pattern and keeps the first, unless the second is
// one of allowed.
func redactUnlessAllowed(pattern *regexp.Regexp, allowed map[string]struct{}, s string) string {
	return pattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := pattern.FindStringSubmatch(match)
		if parts == nil {
			return redactedPlaceholder
		}
		if containsWord(allowed, parts[2]) {
			return match
		}
		return parts[1] + maskValue(parts[2])
	})
}

func redactKeyValues(s string) string {
	return keyValuePattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := keyValuePattern.FindStringSubmatch(match)
		if parts == nil {
			return redactedPlaceholder
		}
		key, operator, value := parts[1], parts[2], parts[3]
		if strings.TrimSpace(operator) == ":" && isProseKey(key) && containsWord(diagnosticAllowlist, value) {
			return match
		}
		return key + operator + maskValue(value)
	})
}

// maskValue replaces value with the placeholder, keeping any surrounding quotes.
func maskValue(value string) string {
	for _, quote := range []string{`\"`, `"`, `'`} {
		inner, isQuoted := strings.CutPrefix(value, quote)
		if !isQuoted {
			continue
		}
		if strings.HasSuffix(inner, quote) {
			return quote + redactedPlaceholder + quote
		}
		return quote + redactedPlaceholder
	}
	return redactedPlaceholder
}

// isProseKey reports whether key is a plain word that error messages put before a colon,
// as in "failed to fetch oauth token: denied".
func isProseKey(key string) bool {
	switch strings.ToLower(key) {
	case "token", "invalid_token", "secret", "password":
		return true
	default:
		return false
	}
}

// containsWord reports whether words has s, ignoring case and trailing punctuation.
func containsWord(words map[string]struct{}, s string) bool {
	trimmed := strings.ToLower(strings.TrimRight(s, ".,:;"))
	_, ok := words[trimmed]
	return ok
}

func truncateUTF8(s string, maxBytes int, suffix string) string {
	if len(s) <= maxBytes {
		return s
	}

	limit := maxBytes - len(suffix)
	if limit <= 0 {
		return suffix[:maxBytes]
	}

	cut := 0
	for cut < limit {
		_, size := utf8.DecodeRuneInString(s[cut:])
		if size == 0 || cut+size > limit {
			break
		}
		cut += size
	}

	return s[:cut] + suffix
}
