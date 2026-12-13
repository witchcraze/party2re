package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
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

type typedNilError struct{}

func (*typedNilError) Error() string { return "never called on nil" }

func TestNewJSONHandlerRedactsProcessWideSlogErrorsUnlessDebug(t *testing.T) {
	rawErr := errors.New("save failed: Duplicate entry 'quoted-secret-value' for key 'name' token=token-secret")
	wantRedacted := "save failed: Duplicate entry '[REDACTED]' token=[REDACTED]"

	for _, tc := range []struct {
		name  string
		level slog.Level
		want  string
	}{
		{"default redacts quoted values and credentials", slog.LevelInfo, wantRedacted},
		{"debug keeps error text", slog.LevelDebug, rawErr.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, attrCase := range []struct {
				name string
				attr slog.Attr
			}{
				{"string error", slog.String("error", rawErr.Error())},
				{"any error", slog.Any("error", rawErr)},
			} {
				t.Run(attrCase.name, func(t *testing.T) {
					var output bytes.Buffer
					l := slog.New(func() slog.Handler { _, h := NewJSONWithHandler(&output, tc.level); return h }())
					l.WarnContext(t.Context(), "action wait not released",
						slog.String("action", "bank_deposit"),
						attrCase.attr,
						slog.String("error_type", reflect.TypeOf(rawErr).String()),
					)

					var record map[string]any
					if err := json.Unmarshal(output.Bytes(), &record); err != nil {
						t.Fatalf("decode log output: %v (%s)", err, output.String())
					}
					if record["error"] != tc.want {
						t.Errorf("error = %q, want %q", record["error"], tc.want)
					}
					if record["error_type"] != "*errors.errorString" {
						t.Errorf("error_type = %#v, want *errors.errorString", record["error_type"])
					}
					if tc.level > slog.LevelDebug {
						if strings.Contains(output.String(), "quoted-secret-value") || strings.Contains(output.String(), "token-secret") {
							t.Fatalf("secret leaked at %v: %s", tc.level, output.String())
						}
					}
				})
			}

			// WithRedactedCause stays redacted even when debug is enabled.
			var redactedOut bytes.Buffer
			slog.New(func() slog.Handler { _, h := NewJSONWithHandler(&redactedOut, tc.level); return h }()).ErrorContext(
				t.Context(), "contest settlement scheduling failed",
				slog.Any("error", WithRedactedCause(rawErr, "safe cause")),
			)
			var record map[string]any
			if err := json.Unmarshal(redactedOut.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record["error"] != "safe cause" {
				t.Errorf("WithRedactedCause via slog.Any error = %q, want %q", record["error"], "safe cause")
			}
		})
	}
}

func TestNewJSONHandlerHonorsLevelCorrelationIDAndSensitiveFiltering(t *testing.T) {
	var output bytes.Buffer
	_, h := NewJSONWithHandler(&output, slog.LevelWarn)
	l := slog.New(h).With(
		slog.String("password", "attached-secret"),
		slog.String("component", "test"),
	)

	ctx := WithCorrelationID(t.Context(), "corr-42")
	l.InfoContext(ctx, "ignored info", slog.String("key", "val"))
	if output.Len() != 0 {
		t.Fatalf("expected Info to be filtered at LevelWarn, got %s", output.String())
	}

	var typedNil *typedNilError
	l.WithGroup("credentials").WarnContext(ctx, "sensitive group", slog.String("user", "hidden-user"))
	l.WarnContext(ctx, "kept warn",
		slog.String("token", "token-val"),
		slog.String("details", "dsn=dsn-secret"),
		slog.Any("error", typedNil),
	)

	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 log lines, got %d: %s", len(lines), output.String())
	}
	if strings.Contains(lines[0], "hidden-user") {
		t.Fatalf("sensitive group leaked value: %s", lines[0])
	}

	var record map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &record); err != nil {
		t.Fatalf("decode warn record: %v", err)
	}
	if record["correlation_id"] != "corr-42" {
		t.Errorf("correlation_id = %#v, want corr-42", record["correlation_id"])
	}
	if record["component"] != "test" {
		t.Errorf("component = %#v, want test", record["component"])
	}
	if record["error"] != "<nil>" {
		t.Errorf("typed nil error = %#v, want <nil>", record["error"])
	}
	for _, secret := range []string{"attached-secret", "token-val", "dsn-secret"} {
		if strings.Contains(lines[1], secret) {
			t.Fatalf("secret %q leaked: %s", secret, lines[1])
		}
	}

	// Nil writer safely discards output for both logger and handler.
	nilLogger, nilHandler := NewJSONWithHandler(nil, slog.LevelInfo)
	nilLogger.Info(t.Context(), "discarded")
	slog.New(nilHandler).Warn("discarded")
}
