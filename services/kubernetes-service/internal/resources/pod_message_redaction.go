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
	// AWS_SECRET_ACCESS_KEY, SECRET_KEY, DB_PASS, x-api-key, AccountKey, sessionToken, Authorization).
	sensitiveKeyPattern = `(?:[a-z0-9_-]*(?:password|passwd|passphrase|secret[-_]?access[-_]?key|secret[-_]?key|client[-_]?secret|private[-_]?key|account[-_]?key|access[-_]?token|refresh[-_]?token|auth[-_]?token|api[-_]?key|secret|token|authorization)|(?:[a-z0-9_-]*[_-])?(?:pwd|pass))`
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
	authHeaderPattern = regexp.MustCompile(
		`(?i)(authorization\s*:\s*[\["'\\]*)(?:((?:bearer|basic|token)\s+)\S+|[^\r\n]+)`,
	)
	standaloneAuthPattern = regexp.MustCompile(
		`(?i)\b(bearer|basic)(\s+)([A-Za-z0-9._~+/=-]{8,})`,
	)
	jwtPattern = regexp.MustCompile(
		`\beyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b`,
	)
	urlCredsPattern = regexp.MustCompile(
		`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s]+)@`,
	)
	providerTokenPattern = regexp.MustCompile(
		`\b(?:AKIA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9_]{16,}|github_pat_[A-Za-z0-9_]{16,}|sk-(?:proj-)?[A-Za-z0-9_-]{16,}|xox[baprs]-[A-Za-z0-9-]{10,})\b`,
	)
	// Matches JSON-style and single-quoted/escaped key-value pairs:
	// "key": "val", "key": "cut-off, \"key\":\"val\", 'key': 'val', "key": 12345.
	quotedKeyValuePattern = regexp.MustCompile(
		`(?i)(?P<prefix>\\?["']` + sensitiveKeyPattern + `\\?["']\s*:\s*)(?:(?P<eqo>\\")(?:\\\\.|[^"\\])*?(?P<eqc>\\"|$)|(?P<dqo>")(?:\\.|[^"\\])*?(?P<dqc>"|$)|(?P<sqo>')(?:\\.|[^'\\])*?(?P<sqc>'|$)|(?P<bare>\[REDACTED\]|[^\s,;}\]]+))`,
	)
	// Matches unquoted key=value or key: value pairs, including quoted values with spaces.
	keyValuePattern = regexp.MustCompile(
		`(?i)\b(?P<key>` + sensitiveKeyPattern + `)(?P<sep>\s*[:=]\s*)(?:(?P<dqo>")(?:\\.|[^"\\])*?(?P<dqc>"|$)|(?P<sqo>')(?:\\.|[^'\\])*?(?P<sqc>'|$)|(?P<bare>\S+))`,
	)

	// diagnosticAllowlist lists common non-secret words that follow standalone
	// "Basic"/"Bearer" or colon-separated "token:"/"secret:"/"password:" in
	// standard Kubernetes and container-registry error messages.
	diagnosticAllowlist = map[string]struct{}{
		"auth":           {},
		"authentication": {},
		"denied":         {},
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
	s = authHeaderPattern.ReplaceAllString(s, `${1}${2}`+redactedPlaceholder)
	s = redactStandaloneAuth(s)
	s = jwtPattern.ReplaceAllString(s, redactedPlaceholder)
	s = urlCredsPattern.ReplaceAllString(s, `${1}`+redactedPlaceholder+`@`)
	s = providerTokenPattern.ReplaceAllString(s, redactedPlaceholder)
	s = redactQuotedKeyValues(s)
	s = redactKeyValues(s)

	return truncateUTF8(s, maxContainerMessageBytes, containerMessageTruncationSuffix)
}

func redactStandaloneAuth(s string) string {
	return standaloneAuthPattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := standaloneAuthPattern.FindStringSubmatch(match)
		if len(parts) != 4 {
			return redactedPlaceholder
		}
		if isDiagnosticWord(parts[3]) {
			return match
		}
		return parts[1] + parts[2] + redactedPlaceholder
	})
}

func redactQuotedKeyValues(s string) string {
	idxPrefix := quotedKeyValuePattern.SubexpIndex("prefix")
	idxEQO := quotedKeyValuePattern.SubexpIndex("eqo")
	idxEQC := quotedKeyValuePattern.SubexpIndex("eqc")
	idxDQO := quotedKeyValuePattern.SubexpIndex("dqo")
	idxDQC := quotedKeyValuePattern.SubexpIndex("dqc")
	idxSQO := quotedKeyValuePattern.SubexpIndex("sqo")
	idxSQC := quotedKeyValuePattern.SubexpIndex("sqc")

	return quotedKeyValuePattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := quotedKeyValuePattern.FindStringSubmatch(match)
		if len(parts) == 0 {
			return redactedPlaceholder
		}
		prefix := parts[idxPrefix]
		switch {
		case parts[idxEQO] != "":
			return prefix + parts[idxEQO] + redactedPlaceholder + parts[idxEQC]
		case parts[idxDQO] != "":
			return prefix + parts[idxDQO] + redactedPlaceholder + parts[idxDQC]
		case parts[idxSQO] != "":
			return prefix + parts[idxSQO] + redactedPlaceholder + parts[idxSQC]
		default:
			return prefix + redactedPlaceholder
		}
	})
}

func redactKeyValues(s string) string {
	idxKey := keyValuePattern.SubexpIndex("key")
	idxSep := keyValuePattern.SubexpIndex("sep")
	idxDQO := keyValuePattern.SubexpIndex("dqo")
	idxDQC := keyValuePattern.SubexpIndex("dqc")
	idxSQO := keyValuePattern.SubexpIndex("sqo")
	idxSQC := keyValuePattern.SubexpIndex("sqc")
	idxBare := keyValuePattern.SubexpIndex("bare")

	return keyValuePattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := keyValuePattern.FindStringSubmatch(match)
		if len(parts) == 0 {
			return redactedPlaceholder
		}
		key, sep := parts[idxKey], parts[idxSep]
		switch {
		case parts[idxDQO] != "":
			return key + sep + parts[idxDQO] + redactedPlaceholder + parts[idxDQC]
		case parts[idxSQO] != "":
			return key + sep + parts[idxSQO] + redactedPlaceholder + parts[idxSQC]
		default:
			val := parts[idxBare]
			if val == redactedPlaceholder {
				return match
			}
			lowerKey := strings.ToLower(key)
			if lowerKey == "authorization" {
				switch strings.ToLower(val) {
				case "bearer", "basic", "token", "digest":
					return match
				}
			}
			if strings.Contains(sep, ":") &&
				(lowerKey == "token" || lowerKey == "secret" || lowerKey == "password") &&
				isDiagnosticWord(val) {
				return match
			}
			return key + sep + redactedPlaceholder
		}
	})
}

func isDiagnosticWord(s string) bool {
	trimmed := strings.ToLower(strings.TrimRight(s, ".,:;"))
	_, ok := diagnosticAllowlist[trimmed]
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
