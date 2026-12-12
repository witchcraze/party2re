package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"log/slog"
)

func TestNewJSONWritesStructuredOperationAndCorrelationFields(t *testing.T) {
	var output bytes.Buffer
	logger := NewJSON(&output, slog.LevelInfo)
	ctx := WithCorrelationID(context.Background(), "request-123")

	logger.Info(ctx, "player.register", slog.String("username", "alice"))

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("decode log output: %v", err)
	}
	if record["operation"] != "player.register" {
		t.Fatalf("operation = %#v", record["operation"])
	}
	if record["correlation_id"] != "request-123" {
		t.Fatalf("correlation_id = %#v", record["correlation_id"])
	}
	if record["username"] != "alice" {
		t.Fatalf("username = %#v", record["username"])
	}
	if record["msg"] != "player.register" {
		t.Fatalf("msg = %#v", record["msg"])
	}
}

func TestLoggerOmitsSensitiveAttributesAndRedactsSensitiveText(t *testing.T) {
	var output bytes.Buffer
	logger := NewJSON(&output, slog.LevelInfo)

	logger.Info(context.Background(), "player.login",
		slog.String("username", "alice"),
		slog.String("password", "password-value"),
		slog.String("session_id", "session-value"),
		slog.String("credential", "credential-value"),
		slog.Group("auth", slog.String("token", "token-value")),
		slog.String("details", "password=password-value session=session-value"),
	)

	logOutput := output.String()
	for _, secret := range []string{"password-value", "session-value", "credential-value", "token-value"} {
		if strings.Contains(logOutput, secret) {
			t.Fatalf("log contains secret %q: %s", secret, logOutput)
		}
	}
	for _, key := range []string{`"password"`, `"session_id"`, `"credential"`, `"token"`} {
		if strings.Contains(logOutput, key) {
			t.Fatalf("log contains sensitive key %q: %s", key, logOutput)
		}
	}
	if !strings.Contains(logOutput, "REDACTED") {
		t.Fatalf("log did not redact sensitive text: %s", logOutput)
	}
}

func TestLoggerRecordsErrorTypeWithoutSecrets(t *testing.T) {
	var output bytes.Buffer
	logger := NewJSON(&output, slog.LevelInfo)

	logger.Error(context.Background(), "player.login", errors.New("password=password-value session=session-value credential=credential-value"))

	logOutput := output.String()
	for _, secret := range []string{"password-value", "session-value", "credential-value"} {
		if strings.Contains(logOutput, secret) {
			t.Fatalf("log contains secret %q: %s", secret, logOutput)
		}
	}
	if !strings.Contains(logOutput, `"error":"*errors.errorString"`) {
		t.Fatalf("log does not contain safe error type: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"operation":"player.login"`) {
		t.Fatalf("log does not contain operation: %s", logOutput)
	}
}

func TestLoggerRedactsErrorCauseUnlessDebug(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"save player: Error 1062 (23000): Duplicate entry 'secret-value' for key 'name'", "save player: Error 1062 (23000): Duplicate entry '[REDACTED]'"},
		{"Duplicate entry 'O'Neil secret-value' for key", "Duplicate entry '[REDACTED]' for key"},
		{"Duplicate entry 'secret-value cut by the driver", "Duplicate entry '[REDACTED]'"},
		{"parse \"redis://u:secret-value@h\": invalid port", "parse '[REDACTED]': invalid port"},
		{"connect: dsn=secret-value failed", "connect: dsn=[REDACTED] failed"},
		{"call: Authorization: Bearer secret-value", "call: Authorization=[REDACTED]"},
		{"call: authorization=Basic secret-value", "call: authorization=[REDACTED]"},
		{"call: Cookie: theme=dark; sid=secret-value", "call: Cookie=[REDACTED]"},
		{"call: cookie=secret-value\nretry failed", "call: cookie=[REDACTED]\nretry failed"},
		{"lookup token=secret-value failed", "lookup token=[REDACTED] failed"},
		{"lookup refresh_token: Bearer secret-value failed", "lookup refresh_token=[REDACTED] failed"},
		{"Error 1040 (08004): Too many connections", "Error 1040 (08004): Too many connections"},
	} {
		for level, want := range map[slog.Level]string{slog.LevelInfo: tt.want, slog.LevelDebug: tt.text} {
			var output bytes.Buffer
			NewJSON(&output, level).Error(context.Background(), "http.request", errors.New(tt.text))
			var record map[string]any
			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record["cause"] != want {
				t.Errorf("%v cause = %q, want %q", level, record["cause"], want)
			}
		}
	}
}

func TestWithRedactedCauseNil(t *testing.T) {
	if err := WithRedactedCause(nil, "safe cause"); err != nil {
		t.Fatalf("WithRedactedCause(nil, ...) = %v, want nil", err)
	}
}

func TestWithRedactedCause(t *testing.T) {
	const firstCause = "backend message redacted"
	const secondCause = "backend lookup failed"
	original := errors.New("private backend message")
	redacted := WithRedactedCause(original, firstCause)
	for _, tc := range []struct {
		name  string
		err   error
		kind  string
		cause string
	}{
		{"once", redacted, "*errors.errorString", firstCause},
		{"twice", WithRedactedCause(redacted, secondCause), "*errors.errorString", secondCause},
		{"missing original type", redactedError{cause: firstCause}, "logging.redactedError", firstCause},
	} {
		for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
			t.Run(tc.name+"/"+level.String(), func(t *testing.T) {
				var output bytes.Buffer
				NewJSON(&output, level).Error(t.Context(), "http.request", tc.err)

				var record map[string]any
				if err := json.Unmarshal(output.Bytes(), &record); err != nil {
					t.Fatal(err)
				}
				if record["error"] != tc.kind || record["cause"] != tc.cause {
					t.Fatalf("error = %q, cause = %q, want %q and %q", record["error"], record["cause"], tc.kind, tc.cause)
				}
			})
		}
	}
}

func TestNopLoggerDiscardsOutput(t *testing.T) {
	logger := Nop()
	ctx := context.Background()
	logger.Info(ctx, "test.op", slog.String("key", "val"))
	logger.Warn(ctx, "test.op", slog.String("key", "val"))
	logger.Error(ctx, "test.op", errors.New("err"), slog.String("key", "val"))
}

func TestNewJSONNilWriterDiscardsOutput(t *testing.T) {
	logger := NewJSON(nil, slog.LevelInfo)
	ctx := context.Background()
	logger.Info(ctx, "test.op", slog.String("key", "val"))
	logger.Warn(ctx, "test.op", slog.String("key", "val"))
	logger.Error(ctx, "test.op", errors.New("err"), slog.String("key", "val"))
}

func TestLoggerWarnLevel(t *testing.T) {
	var output bytes.Buffer
	logger := NewJSON(&output, slog.LevelInfo)

	logger.Warn(context.Background(), "player.warning", slog.Int("attempts", 3))

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("decode log output: %v", err)
	}
	if record["level"] != "WARN" {
		t.Fatalf("level = %#v, want WARN", record["level"])
	}
	if record["operation"] != "player.warning" {
		t.Fatalf("operation = %#v, want player.warning", record["operation"])
	}
	if record["attempts"] != float64(3) {
		t.Fatalf("attempts = %#v, want 3", record["attempts"])
	}
}

func TestLoggerPreservesSafeNonStringAndNestedGroupAttributes(t *testing.T) {
	var output bytes.Buffer
	logger := NewJSON(&output, slog.LevelInfo)

	logger.Info(context.Background(), "character.action",
		slog.Int("level", 5),
		slog.Bool("active", true),
		slog.Group("metadata",
			slog.String("region", "forest"),
			slog.String("api_key", "secret-key-val"),
			slog.Int("stage_id", 10),
		),
	)

	logOutput := output.String()
	if strings.Contains(logOutput, "secret-key-val") || strings.Contains(logOutput, "api_key") {
		t.Fatalf("log contains nested secret: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"level":5`) {
		t.Fatalf("log missing int attribute: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"active":true`) {
		t.Fatalf("log missing bool attribute: %s", logOutput)
	}
	if !strings.Contains(logOutput, `"region":"forest"`) || !strings.Contains(logOutput, `"stage_id":10`) {
		t.Fatalf("log missing safe group attributes: %s", logOutput)
	}
}
