package openapitest

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type document struct {
	Paths map[string]map[string]struct {
		Responses map[string]map[string]any
	}
	Components struct {
		Schemas   map[string]any
		Responses map[string]map[string]any
	}
}

var gatewaySpec struct {
	sync.Once
	doc document
	err error
}

// AssertGatewayResponse checks Gateway JSON, including the submitted action's echo.
func AssertGatewayResponse(t *testing.T, spec []byte, req *http.Request, rec *httptest.ResponseRecorder, requestBody string) {
	t.Helper()
	const prefix = "/api/v1/characters/"
	rest, ok := strings.CutPrefix(req.URL.Path, prefix)
	actor, endpoint, split := strings.Cut(rest, "/")
	if !ok || !split || actor == "" ||
		!(req.Method == http.MethodGet && endpoint == "context" || req.Method == http.MethodPost && endpoint == "actions") {
		return
	}

	gatewaySpec.Do(func() {
		decoder := json.NewDecoder(bytes.NewReader(spec))
		decoder.UseNumber()
		gatewaySpec.err = decoder.Decode(&gatewaySpec.doc)
	})
	if gatewaySpec.err != nil {
		t.Fatalf("decode OpenAPI spec: %v", gatewaySpec.err)
	}
	doc := gatewaySpec.doc
	path := prefix + "{id}/" + endpoint
	response := doc.Paths[path][strings.ToLower(req.Method)].Responses[strconv.Itoa(rec.Code)]
	if ref, ok := response["$ref"].(string); ok {
		response = doc.Components.Responses[strings.TrimPrefix(ref, "#/components/responses/")]
	}
	contentType, _, _ := mime.ParseMediaType(rec.Header().Get("Content-Type"))
	content, _ := response["content"].(map[string]any)
	media, _ := content[contentType].(map[string]any)
	schema, ok := media["schema"].(map[string]any)
	if !ok {
		t.Fatalf("%s %s: no OpenAPI schema for HTTP %d %q", req.Method, path, rec.Code, contentType)
	}
	var payload any
	decoder := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		t.Fatalf("%s %s HTTP %d: decode response: %v", req.Method, path, rec.Code, err)
	}
	if err := CheckPayload(doc.Components.Schemas, schema, payload); err != nil {
		t.Errorf("%s %s HTTP %d (%s): %v", req.Method, path, rec.Code, requestBody, err)
		return
	}
	if endpoint == "actions" && rec.Code == http.StatusOK {
		var submitted struct{ Action string }
		if err := json.Unmarshal([]byte(requestBody), &submitted); err != nil {
			t.Fatalf("decode submitted Gateway action: %v", err)
		}
		echoed := payload.(map[string]any)["action"]
		if echoed != submitted.Action {
			t.Fatalf("Gateway echoed action %q, submitted %q", echoed, submitted.Action)
		}
	}
}
