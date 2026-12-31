package resources_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	maxMessageBytes  = 512
	truncationSuffix = "... [truncated]"
	redacted         = "[REDACTED]"

	// Every credential below is fake. Prefixes are split so secret scanners do not flag this file.
	fakeTokenBody = "FAKEabcdefghijklmnopqrstuvwxyz0123456789"
	fakeGitHubPAT = "ghp" + "_" + fakeTokenBody
	fakeJWT       = "eyJ" + "hbGciOiJIUzI1NiJ9.eyJ" + "zdWIiOiJmYWtlLXVzZXIifQ.FAKEsignature-abc_123"
	fakePEMBody   = "MIIEFAKEKEYBODY0123456789abcdef"
)

func fakePEMBegin(keyType string) string { return "-----BEGIN " + keyType + "PRIVATE KEY-----" }

func fakePEMEnd(keyType string) string { return "-----END " + keyType + "PRIVATE KEY-----" }

// normalisedMessage returns message as reported by GetPod for a terminated container.
func normalisedMessage(t *testing.T, message string) string {
	t.Helper()

	status := terminatedContainer("app", "Error", 1)
	status.State.Terminated.Message = message
	got := getPod(t, newPod("payments", "api", corev1.PodFailed, status))
	if len(got.Containers) != 1 {
		t.Fatalf("expected 1 container, got %d", len(got.Containers))
	}
	return got.Containers[0].StateMessage
}

// podWithMessage returns a pod reporting message from every container message source.
func podWithMessage(message string) *corev1.Pod {
	statuses := func(prefix string) []corev1.ContainerStatus {
		waiting := withLastTermination(waitingContainer(prefix+"-waiting", "CrashLoopBackOff"), "Error", 1)
		waiting.State.Waiting.Message = message
		waiting.LastTerminationState.Terminated.Message = message

		terminated := terminatedContainer(prefix+"-terminated", "Error", 1)
		terminated.State.Terminated.Message = message

		running := withLastTermination(runningContainer(prefix+"-running", true), "Error", 1)
		running.LastTerminationState.Terminated.Message = message

		return []corev1.ContainerStatus{waiting, terminated, running}
	}
	return withInitContainers(
		newPod("payments", "api", corev1.PodRunning, statuses("app")...),
		statuses("init")...,
	)
}

func TestPodService_SanitisesEveryContainerMessage(t *testing.T) {
	t.Parallel()

	longMessage := strings.Repeat("x", 2*maxMessageBytes)
	messages := []struct {
		name    string
		message string
		want    string
	}{
		{
			"redacts secrets",
			"dial postgres://admin:hunter2@db:5432/app failed",
			"dial postgres://" + redacted + "@db:5432/app failed",
		},
		{
			"truncates long messages",
			longMessage,
			longMessage[:maxMessageBytes-len(truncationSuffix)] + truncationSuffix,
		},
	}
	endpoints := []struct {
		name  string
		fetch func(t *testing.T, pod *corev1.Pod) models.Pod
	}{
		{"GetPod", getPod},
		{"ListPods", func(t *testing.T, pod *corev1.Pod) models.Pod {
			t.Helper()
			resp, err := newPodService(t, pod).ListPods(t.Context(), listQuery(t, "", 50), "")
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(resp.Items) != 1 {
				t.Fatalf("expected 1 pod, got %d", len(resp.Items))
			}
			return resp.Items[0]
		}},
	}

	for _, endpoint := range endpoints {
		for _, tc := range messages {
			t.Run(endpoint.name+" "+tc.name, func(t *testing.T) {
				t.Parallel()

				got := endpoint.fetch(t, podWithMessage(tc.message))
				if len(got.Containers) != 3 || len(got.InitContainers) != 3 {
					t.Fatalf("expected 3 containers and 3 init containers, got %d and %d",
						len(got.Containers), len(got.InitContainers))
				}
				for _, containers := range [][]models.PodContainer{got.Containers, got.InitContainers} {
					for _, container := range containers {
						// Kubernetes reports no message for a running state.
						if container.State != "running" && container.StateMessage != tc.want {
							t.Errorf("%s: expected state message %q, got %q",
								container.Name, tc.want, container.StateMessage)
						}
						if container.Termination == nil {
							t.Errorf("%s: expected a termination", container.Name)
							continue
						}
						if container.Termination.Message != tc.want {
							t.Errorf("%s: expected termination message %q, got %q",
								container.Name, tc.want, container.Termination.Message)
						}
					}
				}
			})
		}
	}
}

func TestGetPod_RedactsSecretPatterns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		message  string
		secrets  []string
		wantKept []string
	}{
		{
			"PKCS8 private key",
			"bad key " + fakePEMBegin("") + "\n" + fakePEMBody + "\n" + fakePEMEnd("") + " exit 1",
			[]string{fakePEMBody}, []string{"bad key ", " exit 1"},
		},
		{
			"RSA private key",
			"bad key " + fakePEMBegin("RSA ") + "\n" + fakePEMBody + "\n" + fakePEMEnd("RSA ") + " exit 1",
			[]string{fakePEMBody}, []string{"bad key ", " exit 1"},
		},
		{
			"OpenSSH private key",
			"bad key " + fakePEMBegin("OPENSSH ") + "\n" + fakePEMBody + "\n" + fakePEMEnd("OPENSSH ") + " exit 1",
			[]string{fakePEMBody}, []string{"bad key ", " exit 1"},
		},
		{
			"unclosed private key",
			"bad key " + fakePEMBegin("EC ") + "\n" + fakePEMBody + "\nSECONDLINE" + fakePEMBody,
			[]string{fakePEMBody, "SECONDLINE"}, []string{"bad key "},
		},
		{
			"headless private key from log tail",
			fakePEMBody + "\nSECONDLINE\n" + fakePEMEnd("RSA ") + " exit 1",
			[]string{fakePEMBody, "SECONDLINE"}, []string{" exit 1"},
		},
		{
			"PGP private key block",
			"-----BEGIN " + "PGP PRIVATE KEY BLOCK-----\n" + fakePEMBody + "\n-----END " + "PGP PRIVATE KEY BLOCK----- exit 1",
			[]string{fakePEMBody}, []string{" exit 1"},
		},
		{
			"URL credentials with @ and / in password",
			"dial postgres://u:p@ss/word@host/db refused",
			[]string{"p@ss", "word"}, []string{"dial postgres://" + redacted + "@host/db refused"},
		},
		{
			"URL username-only token",
			"fetch https://faketoken123@github.com/x failed",
			[]string{"faketoken123"}, []string{"fetch https://" + redacted + "@github.com/x failed"},
		},
		{
			"Authorization header with Token scheme",
			"Authorization: Token abcdef123456 failed",
			[]string{"abcdef123456"}, []string{"Authorization: Token " + redacted + " failed"},
		},
		{
			"JSON Authorization header",
			`{"Authorization":"Basic YTpi"}`,
			[]string{"YTpi"}, []string{`"Authorization"`},
		},
		{
			"Go http.Header Authorization map",
			`map[Authorization:[Bearer opaqueSECRET123] Host:[example.com]]`,
			[]string{"opaqueSECRET123"}, []string{"Authorization:", "Host:[example.com]"},
		},
		{
			"quoted Authorization Bearer",
			`Authorization: "Bearer opaqueSECRET123"`,
			[]string{"opaqueSECRET123"}, []string{"Authorization:"},
		},
		{
			"Authorization unknown scheme",
			`Authorization: ApiKey opaqueSECRET123 failed`,
			[]string{"opaqueSECRET123"}, []string{"Authorization: " + redacted},
		},
		{
			"Authorization AWS4-HMAC-SHA256",
			`Authorization: AWS4-HMAC-SHA256 Credential=AKIA123, Signature=SECRETsig`,
			[]string{"SECRETsig"}, []string{"Authorization: " + redacted},
		},
		{
			"text between two private keys",
			fakePEMBegin("") + "\n" + fakePEMBody + "\n" + fakePEMEnd("") + " then " +
				fakePEMBegin("") + "\n" + fakePEMBody + "\n" + fakePEMEnd(""),
			[]string{fakePEMBody}, []string{" then "},
		},
		{
			"bearer authorization header",
			"sent Authorization: Bearer opaque-FAKE.token_123 and got 401",
			[]string{"opaque-FAKE", "token_123"}, []string{"sent Authorization: ", " and got 401"},
		},
		{
			"lowercase bearer authorization header",
			"sent authorization: bearer opaque-FAKE.token_123 and got 401",
			[]string{"opaque-FAKE", "token_123"}, []string{"sent authorization: ", " and got 401"},
		},
		{
			"bearer token without a header name",
			"rejected Bearer opaque-FAKE.token_123 with 401",
			[]string{"opaque-FAKE", "token_123"}, []string{"rejected Bearer ", " with 401"},
		},
		{
			"basic authorization header",
			"sent Authorization: Basic ZmFrZS11c2VyOmZha2UtcGFzcw== and got 401",
			[]string{"ZmFrZS11c2VyOmZha2UtcGFzcw"}, []string{"sent Authorization: ", " and got 401"},
		},
		{
			"JWT",
			"rejected " + fakeJWT + " as expired",
			[]string{"eyJ", "FAKEsignature"}, []string{"rejected ", " as expired"},
		},
		{
			"URL credentials",
			"dial postgres://admin:hunter2@db:5432/app refused",
			[]string{"admin", "hunter2"}, []string{"dial postgres://" + redacted + "@db:5432/app refused"},
		},
		{
			"URL password without a username",
			"dial redis://:hunter2@cache:6379 refused",
			[]string{"hunter2"}, []string{"dial redis://", "@cache:6379 refused"},
		},
		{
			"several secrets",
			"password=hunter2 then " + fakeGitHubPAT + " then https://bob:swordfish@example.com/x",
			[]string{"hunter2", fakeTokenBody, "bob", "swordfish"},
			[]string{"password=", " then ", "@example.com/x"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertRedacted(t, normalisedMessage(t, tc.message), tc.secrets, tc.wantKept)
		})
	}
}

func TestGetPod_RedactsProviderTokens(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, token string }{
		{"AWS access key ID", "AKIA" + "FAKE0123456789AB"},
		{"GitHub personal token", fakeGitHubPAT},
		{"GitHub OAuth token", "gho" + "_" + fakeTokenBody},
		{"GitHub user token", "ghu" + "_" + fakeTokenBody},
		{"GitHub server token", "ghs" + "_" + fakeTokenBody},
		{"GitHub refresh token", "ghr" + "_" + fakeTokenBody},
		{"GitHub fine-grained token", "github" + "_pat_" + fakeTokenBody},
		{"API secret key", "sk" + "-" + fakeTokenBody},
		{"API project key", "sk" + "-proj-" + fakeTokenBody},
		{"Slack bot token", "xoxb" + "-0123456789-" + fakeTokenBody},
		{"Slack app token", "xoxa" + "-0123456789-" + fakeTokenBody},
		{"Slack user token", "xoxp" + "-0123456789-" + fakeTokenBody},
		{"Slack refresh token", "xoxr" + "-0123456789-" + fakeTokenBody},
		{"Slack session token", "xoxs" + "-0123456789-" + fakeTokenBody},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			want := "rejected " + redacted + " by upstream"
			if got := normalisedMessage(t, "rejected "+tc.token+" by upstream"); got != want {
				t.Errorf("expected %q, got %q", want, got)
			}
		})
	}
}

func TestGetPod_RedactsSensitiveKeyValues(t *testing.T) {
	t.Parallel()

	keys := []string{
		"password", "passwd", "pwd", "secret", "token", "api_key", "apikey", "access_token",
		"refresh_token", "auth_token", "client_secret", "private_key",
	}
	forms := []struct{ name, before, between, after string }{
		{"equals", "invalid ", "=", " exit 1"},
		{"colon", "invalid ", ": ", " exit 1"},
		{"JSON", `invalid {"`, `": "`, `", "code": 1}`},
	}
	const value = "hunter2-FAKE"

	for _, key := range keys {
		for _, spelling := range []string{key, strings.ToUpper(key)} {
			for _, form := range forms {
				t.Run(spelling+" "+form.name, func(t *testing.T) {
					t.Parallel()

					got := normalisedMessage(t, form.before+spelling+form.between+value+form.after)
					want := form.before + spelling + form.between + redacted + form.after
					if got != want {
						t.Errorf("expected %q, got %q", want, got)
					}
				})
			}
		}
	}
}

func TestGetPod_RedactsWholeQuotedJSONValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message string
		secrets []string
	}{
		{"spaces", `{"password": "correct horse", "code": 1}`, []string{"correct", "horse"}},
		{"escaped quote", `{"password": "left\"right", "code": 1}`, []string{"left", "right"}},
		{"no space after colon", `{"password":"hunter2", "code": 1}`, []string{"hunter2"}},
		{"cut-off JSON string", `{"password": "hunter2-cut-of`, []string{"hunter2-cut-of"}},
		{"escaped JSON string", `{\"password\":\"hunter2\"}`, []string{"hunter2"}},
		{"numeric JSON value", `{"password": 12345678, "code": 1}`, []string{"12345678"}},
		{"single-quoted JSON", `{'password': 'hunter2', 'code': 1}`, []string{"hunter2"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertRedacted(t, normalisedMessage(t, tc.message), tc.secrets, []string{"password"})
		})
	}
}

func TestGetPod_RedactsQuotedAndPrefixedKeyValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message string
		want    string
	}{
		{
			"double-quoted value with spaces",
			`password="correct horse" exit 1`,
			`password="` + redacted + `" exit 1`,
		},
		{
			"single-quoted value with spaces",
			`password='correct horse' exit 1`,
			`password='` + redacted + `' exit 1`,
		},
		{
			"AWS_SECRET_ACCESS_KEY",
			`AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYFAKEKEY exit 1`,
			`AWS_SECRET_ACCESS_KEY=` + redacted + ` exit 1`,
		},
		{
			"x-api-key header",
			`x-api-key: FAKE-api-key-999 exit 1`,
			`x-api-key: ` + redacted + ` exit 1`,
		},
		{
			"token with provider prefix does not double-bracket",
			`token=` + fakeGitHubPAT + ` exit 1`,
			`token=` + redacted + ` exit 1`,
		},
		{
			"SECRET_KEY",
			`SECRET_KEY=hunter2 exit 1`,
			`SECRET_KEY=` + redacted + ` exit 1`,
		},
		{
			"PGPASSWORD",
			`PGPASSWORD=hunter2 exit 1`,
			`PGPASSWORD=` + redacted + ` exit 1`,
		},
		{
			"DB_PASS",
			`DB_PASS=hunter2 exit 1`,
			`DB_PASS=` + redacted + ` exit 1`,
		},
		{
			"dbPassword camelCase",
			`dbPassword=hunter2 exit 1`,
			`dbPassword=` + redacted + ` exit 1`,
		},
		{
			"passphrase",
			`passphrase=hunter2 exit 1`,
			`passphrase=` + redacted + ` exit 1`,
		},
		{
			"AccountKey",
			`AccountKey=hunter2 exit 1`,
			`AccountKey=` + redacted + ` exit 1`,
		},
		{
			"bare value with commas and semicolons",
			`password=abc,def;ghi exit 1`,
			`password=` + redacted + ` exit 1`,
		},
		{
			"provider token with trailing path inside password=",
			`password=AKIAFAKE0123456789AB/tail exit 1`,
			`password=` + redacted + ` exit 1`,
		},
		{
			"lowercase secret is still redacted",
			`secret: correcthorse exit 1`,
			`secret: ` + redacted + ` exit 1`,
		},
		{
			"camelCase sessionToken",
			`sessionToken=SECRET1 exit 1`,
			`sessionToken=` + redacted + ` exit 1`,
		},
		{
			"camelCase githubToken",
			`githubToken=SECRET2 exit 1`,
			`githubToken=` + redacted + ` exit 1`,
		},
		{
			"bare value with closing brace",
			`password=ab}SECRETtail exit 1`,
			`password=` + redacted + ` exit 1`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := normalisedMessage(t, tc.message); got != tc.want {
				t.Errorf("expected %q, got %q", tc.want, got)
			}
		})
	}
}

func TestGetPod_PreservesDiagnosticMessages(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, message string }{
		{"empty", ""},
		{"crash loop", "back-off 5m0s restarting failed container"},
		{"crash loop with identifiers", "back-off 5m0s restarting failed container=app pod=api-7d9f_payments(0b6f6c1e)"},
		{"image pull", "Error: ImagePullBackOff"},
		{"OOM kill", "OOMKilled"},
		{"missing secret", `secret "db-credentials" not found`},
		{"missing secret key", "couldn't find key password in Secret payments/db-credentials"},
		{"registry without basic auth", "pull access denied: no basic auth credentials"},
		{"basic authentication prose", "server requires basic authentication."},
		{"basic authentication capitalised", "Basic Authentication required"},
		{"registry anonymous token error", "failed to fetch anonymous token: unexpected status from GET request"},
		{"registry anonymous token Get error", `failed to fetch anonymous token: Get "https://registry.example.com/token"`},
		{"registry oauth token denied", "failed to fetch oauth token: denied: requested access to the resource is denied"},
		{"password authentication prose", "invalid password: authentication failed"},
		{"URL without credentials", "Get https://registry.example.com:5000/v2/: connection refused"},
		{"word containing an API key prefix", "evicted by disk-pressure-eviction-threshold-exceeded"},
		{"multi-byte text", "échec du démarrage 世界 😀"},
		{"exactly at the limit", strings.Repeat("x", maxMessageBytes)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := normalisedMessage(t, tc.message); got != tc.message {
				t.Errorf("expected message to be unchanged as %q, got %q", tc.message, got)
			}
		})
	}
}

func TestGetPod_TruncatesOnRuneBoundary(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, message string }{
		{"one byte over the limit", strings.Repeat("x", maxMessageBytes+1)},
		{"two-byte runes", strings.Repeat("é", maxMessageBytes)},
		{"offset two-byte runes", "x" + strings.Repeat("é", maxMessageBytes)},
		{"three-byte runes", strings.Repeat("世", maxMessageBytes)},
		{"offset three-byte runes", "x" + strings.Repeat("世", maxMessageBytes)},
		{"four-byte runes", strings.Repeat("😀", maxMessageBytes)},
		{"four-byte runes offset by one", "x" + strings.Repeat("😀", maxMessageBytes)},
		{"four-byte runes offset by two", "xx" + strings.Repeat("😀", maxMessageBytes)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := normalisedMessage(t, tc.message)
			if !utf8.ValidString(got) {
				t.Errorf("expected valid UTF-8, got %q", got)
			}
			// Trimming to a rune boundary may drop at most utf8.UTFMax-1 bytes.
			if len(got) > maxMessageBytes || len(got) <= maxMessageBytes-utf8.UTFMax {
				t.Errorf("expected length in (%d, %d], got %d",
					maxMessageBytes-utf8.UTFMax, maxMessageBytes, len(got))
			}
			prefix, hasSuffix := strings.CutSuffix(got, truncationSuffix)
			if !hasSuffix {
				t.Fatalf("expected suffix %q, got %q", truncationSuffix, got)
			}
			if !strings.HasPrefix(tc.message, prefix) {
				t.Errorf("expected a prefix of the original message, got %q", prefix)
			}
		})
	}
}

func TestGetPod_RedactsBeforeTruncating(t *testing.T) {
	t.Parallel()

	t.Run("secret crossing the truncation boundary", func(t *testing.T) {
		t.Parallel()

		tail := " " + strings.Repeat("y", maxMessageBytes)
		// Cover every position at which the cut could split the token.
		for start := maxMessageBytes - len(truncationSuffix) - len(fakeGitHubPAT); start < maxMessageBytes; start++ {
			message := strings.Repeat("x", start-1) + " " + fakeGitHubPAT + tail
			got := normalisedMessage(t, message)
			// "gh" appears only in the token, so any occurrence is a leaked fragment.
			if strings.Contains(got, "gh") {
				t.Fatalf("token at byte %d: expected no token fragment, got %q", start, got)
			}
			if !strings.HasSuffix(got, truncationSuffix) {
				t.Fatalf("token at byte %d: expected suffix %q, got %q", start, truncationSuffix, got)
			}
		}
	})

	t.Run("message within the limit once redacted", func(t *testing.T) {
		t.Parallel()

		key := fakePEMBegin("") + "\n" + strings.Repeat(fakePEMBody+"\n", 50) + fakePEMEnd("")
		got := normalisedMessage(t, "bad key "+key+" exit 1")
		assertRedacted(t, got, []string{fakePEMBody}, []string{"bad key ", " exit 1"})
		if strings.HasSuffix(got, truncationSuffix) {
			t.Errorf("expected no truncation after redaction, got %q", got)
		}
	})
}

// assertRedacted checks that message hides every secret and keeps the surrounding diagnostics.
func assertRedacted(t *testing.T, message string, secrets, wantKept []string) {
	t.Helper()

	if !strings.Contains(message, redacted) {
		t.Errorf("expected %s in %q", redacted, message)
	}
	for _, secret := range secrets {
		if strings.Contains(message, secret) {
			t.Errorf("expected %q to be redacted from %q", secret, message)
		}
	}
	for _, kept := range wantKept {
		if !strings.Contains(message, kept) {
			t.Errorf("expected %q to be kept in %q", kept, message)
		}
	}
}
