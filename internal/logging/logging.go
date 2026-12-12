package logging

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
)

// Logger is the application logging boundary. Implementations must keep
// operation names and attributes safe for the configured output.
type Logger interface {
	Info(context.Context, string, ...slog.Attr)
	Warn(context.Context, string, ...slog.Attr)
	Error(context.Context, string, error, ...slog.Attr)
}

type redactedError struct {
	originalType reflect.Type
	cause        string
}

func (e redactedError) Error() string { return e.cause }

// WithRedactedCause keeps the error type and passes only safe text to the logger.
// It returns nil when err is nil.
func WithRedactedCause(err error, cause string) error {
	if err == nil {
		return nil
	}
	if redacted, ok := err.(redactedError); ok {
		redacted.cause = cause
		return redacted
	}
	return redactedError{originalType: reflect.TypeOf(err), cause: cause}
}

type correlationIDKey struct{}

// WithCorrelationID associates a request or workflow identifier with logs
// written using ctx.
func WithCorrelationID(ctx context.Context, id string) context.Context { //lint:ignore production-deadcode tracked in #3412
	return context.WithValue(ctx, correlationIDKey{}, id)
}

// NewJSON creates a structured logger that writes JSON records at or above level
// to w. Error text is redacted unless level enables debug records. A nil writer
// discards output.
func NewJSON(w io.Writer, level slog.Level) Logger {
	if w == nil {
		w = io.Discard
	}
	return &slogLogger{
		logger: slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
			Level: level,
		})),
	}
}

// Nop creates a logger that discards records.
func Nop() Logger {
	return NewJSON(io.Discard, slog.LevelInfo)
}

type slogLogger struct {
	logger *slog.Logger
}

func (l *slogLogger) Info(ctx context.Context, operation string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelInfo, operation, nil, attrs)
}

func (l *slogLogger) Warn(ctx context.Context, operation string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelWarn, operation, nil, attrs)
}

func (l *slogLogger) Error(ctx context.Context, operation string, err error, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelError, operation, err, attrs)
}

func (l *slogLogger) log(ctx context.Context, level slog.Level, operation string, err error, attrs []slog.Attr) {
	safe := make([]slog.Attr, 0, len(attrs)+3)
	for _, attr := range attrs {
		if sanitized, ok := sanitizeAttr(attr); ok {
			safe = append(safe, sanitized)
		}
	}

	record := []slog.Attr{slog.String("operation", operation)}
	if correlationID, ok := ctx.Value(correlationIDKey{}).(string); ok && correlationID != "" {
		record = append(record, slog.String("correlation_id", correlationID))
	}
	record = append(record, safe...)
	if err != nil {
		errorType := reflect.TypeOf(err)
		if redacted, ok := err.(redactedError); ok && redacted.originalType != nil {
			errorType = redacted.originalType
		}
		cause := err.Error()
		if !l.logger.Enabled(ctx, slog.LevelDebug) {
			cause = redactText(cause)
		}
		record = append(record, slog.String("error", errorType.String()), slog.String("cause", cause))
	}
	l.logger.LogAttrs(ctx, level, operation, record...)
}

var sensitiveKeys = map[string]struct{}{
	"accesstoken":      {},
	"apikey":           {},
	"authorization":    {},
	"connectionstring": {},
	"credential":       {},
	"credentials":      {},
	"cookie":           {},
	"databaseurl":      {},
	"dbdsn":            {},
	"dsn":              {},
	"error":            {},
	"password":         {},
	"passwordhash":     {},
	"passwd":           {},
	"refreshtoken":     {},
	"secret":           {},
	"session":          {},
	"sessionid":        {},
	"token":            {},
}

// sensitiveText hides Authorization and Cookie to the end of the line because
// those headers hold several space-separated parts.
var sensitiveText = regexp.MustCompile(`(?i)(authorization|cookie)\s*[:=].*|(password|passwd|session(?:[_-]?id)?|credential(?:s)?|token|api[_-]?key|secret|dsn)\s*[:=]\s*(?:"[^"]*"|'[^']*'|(?:bearer|basic)\s+\S+|\S+)`)

func redactCredentials(text string) string {
	return sensitiveText.ReplaceAllString(text, "$1$2=[REDACTED]")
}

// quotedText runs to the last quote because a quoted value may itself contain
// quotes, or to the end when a driver truncated the closing one.
var quotedText = regexp.MustCompile("(?s)(?:'|\"|`).*(?:'|\"|`)|(?:'|\"|`).*")

// redactText keeps the wording of an error and hides the values that drivers
// quote into it, such as a duplicate key or a connection user.
func redactText(text string) string {
	return redactCredentials(quotedText.ReplaceAllString(text, "'[REDACTED]'"))
}

func sanitizeAttr(attr slog.Attr) (slog.Attr, bool) {
	if isSensitiveKey(attr.Key) {
		return slog.Attr{}, false
	}
	if attr.Value.Kind() == slog.KindGroup {
		group := attr.Value.Group()
		safe := make([]slog.Attr, 0, len(group))
		for _, child := range group {
			if sanitized, ok := sanitizeAttr(child); ok {
				safe = append(safe, sanitized)
			}
		}
		attr.Value = slog.GroupValue(safe...)
		return attr, true
	}
	if attr.Value.Kind() == slog.KindString {
		attr.Value = slog.StringValue(redactCredentials(attr.Value.String()))
	}
	return attr, true
}

func isSensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, key))
	for sensitive := range sensitiveKeys {
		if normalized == sensitive || strings.Contains(normalized, sensitive) {
			return true
		}
	}
	return false
}
