package http

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/witchcraze/party2re/internal/validation"
)

// maxRequestBodyBytes is the maximum accepted request body size (64 KiB).
// No legitimate game API call requires more than this.
const maxRequestBodyBytes = 64 * 1024

// decodeJSON decodes a required JSON request body into dst using RFC 7493
// semantics: Content-Type must be application/json, body size is capped at
// 64 KiB, duplicate member names and invalid UTF-8 are rejected, field matching
// is exact and case-sensitive, unknown fields are disallowed, and exactly one
// JSON document must be present.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	ct := r.Header.Get("Content-Type")
	if ct != "application/json" {
		writeAppError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json.")
		return false
	}
	server := w
	if fw, ok := w.(*failureWriter); ok {
		server = fw.ResponseWriter // MaxBytesReader closes the connection only through net/http's own writer
	}
	r.Body = http.MaxBytesReader(server, r.Body, maxRequestBodyBytes)
	if err := jsonv2.UnmarshalRead(r.Body, dst, jsonv2.RejectUnknownMembers(true)); err != nil {
		writeAppError(w, http.StatusBadRequest, "INVALID_REQUEST_BODY", "Invalid JSON body.")
		return false
	}
	return true
}

// decodeOptionalJSON decodes an optional JSON request body into dst.
// If no body was provided (nil, http.NoBody, or 0 content length), it returns true without modifying dst.
// If a body is provided, it enforces Content-Type: application/json, maximum body size (64 KiB),
// RFC 7493 validity (unique member names, valid UTF-8), exact unknown-field rejection,
// and verifies that the body contains exactly one valid JSON document.
// On decoding failure, it writes an appropriate error response (415 or 400) and returns false.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return true
	}

	if r.ContentLength < 0 {
		var buf [1]byte
		n, err := r.Body.Read(buf[:])
		if err == io.EOF && n == 0 {
			return true
		}
		if err != nil && n == 0 {
			writeAppError(w, http.StatusBadRequest, "INVALID_REQUEST_BODY", "Invalid request body.")
			return false
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf[:n]), r.Body))
	}

	return decodeJSON(w, r, dst)
}

// decodeActionParams uses the same strict typed decoding as request bodies.
// Checking raw fields prevents JSON null from silently becoming a Go zero
// value. Actor identity is supplied separately from the authenticated path.
func decodeActionParams(raw json.RawMessage, required []string, dst any) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	var fields map[string]jsontext.Value
	if err := jsonv2.Unmarshal(raw, &fields); err != nil || fields == nil {
		return errors.New("params must be an object")
	}
	for name, value := range fields {
		if strings.EqualFold(name, "character_id") || strings.EqualFold(name, "player_id") {
			return errors.New("actor overrides are forbidden")
		}
		// No command schema declares a nullable input.
		if value.Kind() == 'n' {
			return errors.New("null action parameter")
		}
	}
	for _, name := range required {
		if _, exists := fields[name]; !exists {
			return errors.New("missing required action parameter")
		}
	}
	return jsonv2.Unmarshal(raw, dst, jsonv2.RejectUnknownMembers(true))
}

// checkTextParams rejects unsafe characters in every string value token in params
// (nested values included) and relies on jsontext to reject invalid UTF-8,
// duplicate member names, or trailing data. With strip it first removes legacy
// decode_pt characters (CR/LF and combining-mark runs) and returns the cleaned JSON.
func checkTextParams(raw json.RawMessage, strip bool) (json.RawMessage, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf)
	changed := false
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		if tok.Kind() == '"' && !isObjectName(dec) {
			s := tok.String()
			cleaned := s
			if strip {
				cleaned = validation.StripLegacyText(s)
			}
			if err := validation.CheckText(cleaned); err != nil {
				return nil, err
			}
			if cleaned != s {
				changed = true
			}
			tok = jsontext.String(cleaned)
		}
		if err := enc.WriteToken(tok); err != nil {
			return nil, err
		}
		if dec.StackDepth() == 0 {
			break
		}
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, errors.New("trailing data in params")
	}
	if !changed {
		return raw, nil
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func isObjectName(dec *jsontext.Decoder) bool {
	kind, length := dec.StackIndex(dec.StackDepth())
	return kind == '{' && length%2 == 1
}
