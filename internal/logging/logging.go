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
func WithCorrelationID(ctx context.Context, id string) context.Context { //lint:ignore production-deadcode correlation ID context seam for cross-package logging tests (internal/player)
	return context.WithValue(ctx, correlationIDKey{}, id)
}

// NewJSONWithHandler creates a structured logger and its underlying sanitizing
// slog.Handler writing JSON records at or above level to w. Sharing the handler
// with slog.SetDefault enforces the same format, level, and redaction policy
// for process-wide slog callers. Error attributes and error values redact
// quoted text and credentials unless level enables debug records. A nil writer
// discards output.
func NewJSONWithHandler(w io.Writer, level slog.Level) (Logger, slog.Handler) {
	if w == nil {
		w = io.Discard
	}
	debug := level <= slog.LevelDebug
	h := &sanitizingHandler{
		next: slog.NewJSONHandler(w, &slog.HandlerOptions{
			Level: level,
			ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
				return sanitizeAttr(groups, attr, debug)
			},
		}),
	}
	return &slogLogger{logger: slog.New(h)}, h
}

// NewJSON creates a structured logger that writes JSON records at or above level
// to w. Error text is redacted unless level enables debug records. A nil writer
// discards output.
func NewJSON(w io.Writer, level slog.Level) Logger {
	logger, _ := NewJSONWithHandler(w, level)
	return logger
}

// Nop creates a logger that discards records.
func Nop() Logger {
	return NewJSON(io.Discard, slog.LevelInfo)
}

type sanitizingHandler struct {
	next slog.Handler
}

func (h *sanitizingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *sanitizingHandler) Handle(ctx context.Context, r slog.Record) error {
	if correlationID, ok := ctx.Value(correlationIDKey{}).(string); ok && correlationID != "" {
		r = r.Clone()
		r.AddAttrs(slog.String("correlation_id", correlationID))
	}
	return h.next.Handle(ctx, r)
}

func (h *sanitizingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &sanitizingHandler{next: h.next.WithAttrs(attrs)}
}

func (h *sanitizingHandler) WithGroup(name string) slog.Handler {
	return &sanitizingHandler{next: h.next.WithGroup(name)}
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
	record := make([]slog.Attr, 0, len(attrs)+3)
	record = append(record, slog.String("operation", operation))
	record = append(record, attrs...)
	if err != nil {
		errorType := reflect.TypeOf(err)
		if redacted, ok := err.(redactedError); ok && redacted.originalType != nil {
			errorType = redacted.originalType
		}
		record = append(record, slog.String("error", errorType.String()), slog.String("cause", err.Error()))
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

func sanitizeAttr(groups []string, attr slog.Attr, debug bool) slog.Attr {
	if len(groups) == 0 && (attr.Key == slog.TimeKey || attr.Key == slog.LevelKey || attr.Key == slog.SourceKey) {
		return attr
	}
	for _, group := range groups {
		if isSensitiveKey(group) {
			return slog.Attr{}
		}
	}
	if isSensitiveKey(attr.Key) {
		return slog.Attr{}
	}
	if attr.Value.Kind() == slog.KindAny {
		if err, ok := attr.Value.Any().(error); ok {
			text := formatErrorValue(err)
			if !debug {
				text = redactText(text)
			}
			return slog.String(attr.Key, text)
		}
	}
	if attr.Value.Kind() == slog.KindString {
		if isErrorTextKey(attr.Key) {
			if !debug {
				attr.Value = slog.StringValue(redactText(attr.Value.String()))
			}
			return attr
		}
		attr.Value = slog.StringValue(redactCredentials(attr.Value.String()))
	}
	return attr
}

func formatErrorValue(err error) string {
	if err == nil {
		return ""
	}
	if v := reflect.ValueOf(err); v.Kind() == reflect.Pointer && v.IsNil() {
		return "<nil>"
	}
	return err.Error()
}

func isErrorTextKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "error", "err", "cause":
		return true
	default:
		return false
	}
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
