package http

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type testPayload struct {
	Name  string     `json:"name"`
	Count int        `json:"count"`
	Child *testChild `json:"child,omitempty"`
}

type testChild struct {
	ID string `json:"id"`
}

func TestDecodeOptionalJSON_Direct(t *testing.T) {
	tests := []struct {
		name        string
		body        io.Reader
		contentType string
		wantOK      bool
		wantStatus  int
		wantPayload testPayload
	}{
		{
			name:        "nil body is accepted as absent",
			body:        nil,
			wantOK:      true,
			wantPayload: testPayload{},
		},
		{
			name:        "http.NoBody is accepted as absent",
			body:        http.NoBody,
			wantOK:      true,
			wantPayload: testPayload{},
		},
		{
			name:        "empty reader is accepted as absent",
			body:        strings.NewReader(""),
			wantOK:      true,
			wantPayload: testPayload{},
		},
		{
			name:        "valid json document with application/json succeeds",
			body:        strings.NewReader(`{"name":"hero","count":42}`),
			contentType: "application/json",
			wantOK:      true,
			wantPayload: testPayload{Name: "hero", Count: 42},
		},
		{
			name:        "valid json with surrounding whitespace succeeds",
			body:        strings.NewReader("  \n  {\"name\":\"hero\",\"count\":42}  \n  "),
			contentType: "application/json",
			wantOK:      true,
			wantPayload: testPayload{Name: "hero", Count: 42},
		},
		{
			name:        "null into non-pointer field zeros cleanly",
			body:        strings.NewReader(`{"name":null,"count":null}`),
			contentType: "application/json",
			wantOK:      true,
			wantPayload: testPayload{},
		},
		{
			name:        "malformed json returns 400",
			body:        strings.NewReader(`{"name":`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "unknown field returns 400",
			body:        strings.NewReader(`{"name":"hero","extra":1}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "wrong-case field returns 400",
			body:        strings.NewReader(`{"Name":"hero"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "mixed-case fields return 400",
			body:        strings.NewReader(`{"name":"hero","Name":"hero"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "top-level duplicate key returns 400",
			body:        strings.NewReader(`{"name":"hero","name":"villain"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "unicode-escaped duplicate key returns 400",
			body:        strings.NewReader(`{"name":"hero","na\u006de":"villain"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "nested duplicate key returns 400",
			body:        strings.NewReader(`{"name":"hero","child":{"id":"a","id":"b"}}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "invalid utf-8 byte returns 400",
			body:        strings.NewReader("{\"name\":\"a\xffb\"}"),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "unpaired utf-16 surrogate returns 400",
			body:        strings.NewReader(`{"name":"a\uD800b"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "unsupported content type returns 415",
			body:        strings.NewReader(`{"name":"hero"}`),
			contentType: "text/plain",
			wantOK:      false,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:        "missing content type on non-empty body returns 415",
			body:        strings.NewReader(`{"name":"hero"}`),
			contentType: "",
			wantOK:      false,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:        "multiple json documents returns 400",
			body:        strings.NewReader(`{"name":"hero"}{"name":"villain"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "trailing garbage returns 400",
			body:        strings.NewReader(`{"name":"hero"} unexpected trailing content`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "oversized body (> 64 KiB) returns 400",
			body:        strings.NewReader(`{"name":"` + strings.Repeat("x", 65*1024) + `"}`),
			contentType: "application/json",
			wantOK:      false,
			wantStatus:  http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var req *http.Request
			if tc.body != nil {
				req = httptest.NewRequest(http.MethodPost, "/test", tc.body)
				if tc.contentType != "" {
					req.Header.Set("Content-Type", tc.contentType)
				}
			} else {
				req = httptest.NewRequest(http.MethodPost, "/test", nil)
			}

			rec := httptest.NewRecorder()
			var got testPayload
			ok := decodeOptionalJSON(rec, req, &got)

			if ok != tc.wantOK {
				t.Fatalf("decodeOptionalJSON returned ok=%v, want %v", ok, tc.wantOK)
			}

			if !tc.wantOK {
				if rec.Code != tc.wantStatus {
					t.Errorf("status = %d, want %d; body: %s", rec.Code, tc.wantStatus, rec.Body.String())
				}
			} else {
				if got != tc.wantPayload {
					t.Errorf("got payload %+v, want %+v", got, tc.wantPayload)
				}
			}
		})
	}
}

func TestDecodeJSON_StrictRFC3339Timestamps(t *testing.T) {
	type timestampPayload struct {
		At *time.Time `json:"at"`
	}
	for _, tc := range []struct {
		name   string
		body   string
		wantOK bool
	}{
		{name: "valid RFC 3339", body: `{"at":"2026-12-06T10:00:00Z"}`, wantOK: true},
		{name: "valid RFC 3339 with offset", body: `{"at":"2026-12-06T10:00:00+09:00"}`, wantOK: true},
		{name: "null pointer timestamp", body: `{"at":null}`, wantOK: true},
		{name: "loose space separator rejected", body: `{"at":"2026-12-06 10:00:00Z"}`, wantOK: false},
		{name: "missing timezone rejected", body: `{"at":"2026-12-06T10:00:00"}`, wantOK: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			var got timestampPayload
			ok := decodeJSON(rec, req, &got)
			if ok != tc.wantOK {
				t.Fatalf("decodeJSON(%s) ok=%v, want %v (status=%d body=%s)", tc.body, ok, tc.wantOK, rec.Code, rec.Body.String())
			}
			if !tc.wantOK && rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestDecodeOptionalJSON_ChunkedEmptyBody(t *testing.T) {
	// Simulate unknown Content-Length (-1) with empty body reader
	req := httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader(nil))
	req.ContentLength = -1
	rec := httptest.NewRecorder()

	var got testPayload
	ok := decodeOptionalJSON(rec, req, &got)
	if !ok {
		t.Fatalf("expected chunked empty body to be accepted as optional, got ok=false (code=%d)", rec.Code)
	}
}

func TestDecodeActionParams(t *testing.T) {
	for _, tc := range []struct {
		name     string
		raw      string
		required []string
		wantFail bool
		want     testPayload
	}{
		{name: "valid", raw: `{"name":"hero","count":2}`, required: []string{"name"}, want: testPayload{Name: "hero", Count: 2}},
		{name: "empty raw defaults to object", raw: ``, want: testPayload{}},
		{name: "optional null rejected", raw: `{"count":null}`, wantFail: true},
		{name: "required null rejected", raw: `{"name":null}`, required: []string{"name"}, wantFail: true},
		{name: "missing required rejected", raw: `{"count":1}`, required: []string{"name"}, wantFail: true},
		{name: "actor character_id override rejected", raw: `{"name":"hero","character_id":"other"}`, wantFail: true},
		{name: "actor player_id override rejected", raw: `{"name":"hero","PLAYER_ID":"other"}`, wantFail: true},
		{name: "unknown field rejected", raw: `{"name":"hero","extra":1}`, wantFail: true},
		{name: "wrong-case field rejected", raw: `{"Name":"hero"}`, wantFail: true},
		{name: "mixed-case field rejected", raw: `{"name":"hero","NAME":"hero"}`, wantFail: true},
		{name: "exact duplicate rejected", raw: `{"name":"hero","name":"villain"}`, wantFail: true},
		{name: "nested duplicate rejected", raw: `{"name":"hero","child":{"id":"1","id":"2"}}`, wantFail: true},
		{name: "invalid utf-8 rejected", raw: "{\"name\":\"a\xffb\"}", wantFail: true},
		{name: "unpaired surrogate rejected", raw: `{"name":"a\uD800b"}`, wantFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got testPayload
			err := decodeActionParams(json.RawMessage(tc.raw), tc.required, &got)
			if (err != nil) != tc.wantFail {
				t.Fatalf("decodeActionParams(%q) err=%v, wantFail=%v", tc.raw, err, tc.wantFail)
			}
			if !tc.wantFail && got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCheckTextParams(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		want     string
		wantFail bool
	}{
		{raw: ``, want: ``},
		{raw: `[]`, want: `[]`},
		{raw: `{"name":"a,;<>","body":"a\r\nb","count":1}`, want: `{"name":"a,;<>","body":"ab","count":1}`},
		{raw: `{"name":"e\u0300\u0301\u036f","thai":"ก\u0E34\u0E3A\u0E47\u0E4Eข"}`, want: `{"name":"e","thai":"กข"}`},
		{raw: `{"name":["ok\n","か\u3099"]}`, want: "{\"name\":[\"ok\",\"か\u3099\"]}"},
		{raw: `{"bio":{"hobby":"a\r\nb\u0301"}}`, want: `{"bio":{"hobby":"ab"}}`},
		// Case-different keys are distinct RFC 7493 members; checkTextParams normalizes
		// and validates every string value under all keys before typed decoding rejects unknown casing.
		{raw: `{"name":"ok","NAME":"ok"}`, want: `{"name":"ok","NAME":"ok"}`},
		{raw: `{"name":"a\nb","NAME":"c\nd"}`, want: `{"name":"ab","NAME":"cd"}`},
		{raw: `{"name":[{"id":"ok","ID":"ok"}]}`, want: `{"name":[{"id":"ok","ID":"ok"}]}`},
		{raw: `{"name":"ok","NAME":"a\u202eb"}`, wantFail: true},
		{raw: `{"name":"a\tb"}`, wantFail: true},
		{raw: `{"body":"a\u0007b"}`, wantFail: true},
		{raw: `{"body":"a\u202eb"}`, wantFail: true},
		{raw: `{"name":["ok","a\u200bb"]}`, wantFail: true},
		{raw: `{"name":[{"id":"a\u0085b"}]}`, wantFail: true},
		{raw: `{"phrase":"a\u2028b"}`, wantFail: true},
		{raw: `{"phrase":"a\u2029b"}`, wantFail: true},
		{raw: `{"name":"Z\u20D0\u20D1\u20D2"}`, wantFail: true},
		{raw: "{\"name\":\"\xff\"}", wantFail: true},
		{raw: `{"name":"a\uD800b"}`, wantFail: true},
		{raw: `{"name":"a\u202eb","name":null}`, wantFail: true},
		{raw: `{"name":"ok","na\u006de":"ok"}`, wantFail: true},
		{raw: `{"name":[{"id":"ok","id":null}]}`, wantFail: true},
		{raw: `   `, wantFail: true},
		{raw: `{"name":`, wantFail: true},
		{raw: `{} {}`, wantFail: true},
	} {
		got, err := checkTextParams([]byte(tc.raw), true)
		if (err != nil) != tc.wantFail {
			t.Errorf("checkTextParams(%q) err = %v; wantFail=%v", tc.raw, err, tc.wantFail)
			continue
		}
		if !tc.wantFail && string(got) != tc.want {
			t.Errorf("checkTextParams(%q) = %s; want %s", tc.raw, got, tc.want)
		}
	}
}

func TestCheckTextParamsVerbatim(t *testing.T) {
	kept := json.RawMessage(`{"a":"e\u0301 ","b":["がé"]}`)
	if got, err := checkTextParams(kept, false); err != nil || string(got) != string(kept) {
		t.Fatalf("got %s, %v", got, err)
	}
	for _, raw := range []string{`{"a":"x\ny"}`, `{"a":["x\u0000"]}`, `{"a":"x\u2028y"}`, `{"a":"x\u2029y"}`, `{"a":"x\u200by"}`, `{"a":{"b":"x\u202ey"}}`, `{"a":"e\u0301\u0301\u0301\u0301\u0301\u0301"}`, `{"a":"x"} 1`} {
		if got, err := checkTextParams(json.RawMessage(raw), false); err == nil {
			t.Errorf("accepted %s as %s", raw, got)
		}
	}
}
