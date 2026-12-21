package services

import (
	"strings"
	"testing"
)

func TestLogRedaction(t *testing.T) {
	input := "startup successful\npassword=\"my password\" api_key='abc123'\nAuthorization: Bearer very-long-token\npostgres://user:welcomepassword@example\nsk-fakekey123456789123456\n-----BEGIN OPENSSH PRIVATE KEY-----\nsomeprivatekey\n-----END OPENSSH PRIVATE KEY-----"
	got := RedactLogs(input)
	for _, secret := range []string{"my password", "abc123", "very-long-token", "welcomepassword", "sk-fakekey", "someprivatekey"} {
		if strings.Contains(got, secret) {
			t.Errorf("log sanitizer retained a test secret: %q", secret)
		}
	}
	if !strings.Contains(got, "startup successful") {
		t.Fatal("log sanitizer removed unrelated output")
	}
}
