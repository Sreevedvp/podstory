package core

import "testing"

func TestDefaultRedactor(t *testing.T) {
	// The tokens are invented, and put together so that scanners do not report them.
	for line, want := range map[string]string{
		`password=hunter2 user=bob`:                                      `password=[redacted] user=bob`,
		`DB_PASSWORD: "two words", next`:                                 `DB_PASSWORD: "[redacted]", next`,
		`{"user":"bob","client_secret":"a\\b","n":1}`:                    `{"user":"bob","client_secret":"[redacted]","n":1}`,
		`body="{\"password\":\"hunter2\",\"n\":1}"`:                      `body="{\"password\":\"[redacted]\",\"n\":1}"`,
		`url=/cb?access_token=abc&x=1`:                                   `url=/cb?access_token=[redacted]&x=1`,
		"\x1b[36mapi_key=\x1b[0mabc123 done":                             "\x1b[36mapi_key=\x1b[0m[redacted] done",
		`Authorization: Bearer abcdefghijkl`:                             `Authorization: Bearer [redacted]`,
		`postgres://app:s3cret@db:5432/app`:                              `postgres://app:[redacted]@db:5432/app`,
		`got eyJhbGciOiJI` + `UzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl ok`:  `got [redacted] ok`,
		`key AKIA` + `ABCDEFGHIJKLMNOP used`:                             `key [redacted] used`,
		`push with ghp_` + `abcdefghijklmnopqrstuvwxyz0123456789 failed`: `push with [redacted] failed`,
		// These hold no secret and stay readable.
		`the password is wrong`:          `the password is wrong`,
		`tokens=500 token_count=3`:       `tokens=500 token_count=3`,
		`GET http://api:8080/v1/x 200`:   `GET http://api:8080/v1/x 200`,
		`secretName not set`:             `secretName not set`,
		`basic auth is off`:              `basic auth is off`,
		`{"level":"info","msg":"hello"}`: `{"level":"info","msg":"hello"}`,
	} {
		if got := string(DefaultRedactor().Redact([]byte(line))); got != want {
			t.Errorf("%q\n got %q\nwant %q", line, got, want)
		}
	}
}

func BenchmarkDefaultRedactor(b *testing.B) {
	line := []byte(`{"level":"info","msg":"payment accepted","payment":48213,"host":"api-8c9fcf4d7-6ngjw","path":"/v1/pay"}`)
	for b.Loop() {
		DefaultRedactor().Redact(line)
	}
}
