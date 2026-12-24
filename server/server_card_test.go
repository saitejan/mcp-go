package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func testServerCard() mcp.ServerCard {
	return mcp.ServerCard{
		Name:        "io.github.example/test-server",
		Version:     "1.0.0",
		Description: "Test server",
		Remotes: []mcp.ServerCardRemote{{
			Type: mcp.ServerCardRemoteStreamableHTTP,
			URL:  "https://mcp.example.com/mcp",
		}},
	}
}

func cardRequest(t *testing.T, h http.Handler, method string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/mcp/server-card", nil)
	maps.Copy(req.Header, header)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestServerCardPath(t *testing.T) {
	tests := map[string]string{
		"/mcp":     "/mcp/server-card",
		"/mcp/":    "/mcp/server-card",
		"mcp":      "/mcp/server-card",
		"/api/mcp": "/api/mcp/server-card",
		"/":        "/server-card",
		"":         "/server-card",
	}
	for in, want := range tests {
		assert.Equal(t, want, server.ServerCardPath(in), "ServerCardPath(%q)", in)
	}
}

func TestNewServerCardHandler_GET(t *testing.T) {
	h := server.NewServerCardHandler(testServerCard())
	rec := cardRequest(t, h, http.MethodGet, http.Header{"Accept": {mcp.ServerCardMediaType}})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, mcp.ServerCardMediaType, rec.Header().Get("Content-Type"))
	assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "ETag", rec.Header().Get("Access-Control-Expose-Headers"))
	etag := rec.Header().Get("ETag")
	assert.Regexp(t, `^"[0-9a-f]{32}"$`, etag)

	var got mcp.ServerCard
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, mcp.ServerCardSchemaURL, got.Schema, "an empty $schema is filled in")
	assert.Equal(t, "io.github.example/test-server", got.Name)
	assert.NoError(t, got.Validate())

	again := cardRequest(t, h, http.MethodGet, nil)
	assert.Equal(t, etag, again.Header().Get("ETag"), "the ETag is stable across requests")
	assert.Equal(t, rec.Body.String(), again.Body.String())

	other := testServerCard()
	other.Version = "1.0.1"
	changed := cardRequest(t, server.NewServerCardHandler(other), http.MethodGet, nil)
	assert.NotEqual(t, etag, changed.Header().Get("ETag"), "a different card gets a different ETag")
}

func TestNewServerCardHandler_KeepsGivenSchema(t *testing.T) {
	card := testServerCard()
	card.Schema = "https://example.com/other.json"
	rec := cardRequest(t, server.NewServerCardHandler(card), http.MethodGet, nil)

	var got mcp.ServerCard
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, "https://example.com/other.json", got.Schema)
}

func TestNewServerCardHandler_IfNoneMatch(t *testing.T) {
	h := server.NewServerCardHandler(testServerCard())
	etag := cardRequest(t, h, http.MethodGet, nil).Header().Get("ETag")
	require.NotEmpty(t, etag)

	tests := []struct {
		name        string
		ifNoneMatch []string
		want        int
	}{
		{name: "same tag", ifNoneMatch: []string{etag}, want: http.StatusNotModified},
		{name: "weak form", ifNoneMatch: []string{"W/" + etag}, want: http.StatusNotModified},
		{name: "in a list", ifNoneMatch: []string{`"old", ` + etag}, want: http.StatusNotModified},
		{name: "in a second header line", ifNoneMatch: []string{`"old"`, etag}, want: http.StatusNotModified},
		{name: "star", ifNoneMatch: []string{"*"}, want: http.StatusNotModified},
		{name: "other tag", ifNoneMatch: []string{`"old"`}, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := cardRequest(t, h, http.MethodGet, http.Header{"If-None-Match": tt.ifNoneMatch})
			assert.Equal(t, tt.want, rec.Code)
			assert.Equal(t, etag, rec.Header().Get("ETag"))
			assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
			if tt.want == http.StatusNotModified {
				assert.Empty(t, rec.Body.String())
			}
		})
	}
}

func TestNewServerCardHandler_HEAD(t *testing.T) {
	rec := cardRequest(t, server.NewServerCardHandler(testServerCard()), http.MethodHead, nil)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, mcp.ServerCardMediaType, rec.Header().Get("Content-Type"))
	assert.NotEmpty(t, rec.Header().Get("ETag"))
	assert.Empty(t, rec.Body.String())
}

func TestNewServerCardHandler_Preflight(t *testing.T) {
	rec := cardRequest(t, server.NewServerCardHandler(testServerCard()), http.MethodOptions, http.Header{
		"Origin":                         {"https://client.example"},
		"Access-Control-Request-Method":  {"GET"},
		"Access-Control-Request-Headers": {"content-type, if-none-match"},
	})
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, rec.Header().Get("Access-Control-Allow-Methods"), "GET")
	assert.Equal(t, "Content-Type, If-None-Match", rec.Header().Get("Access-Control-Allow-Headers"))
}

func TestNewServerCardHandler_MethodNotAllowed(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := cardRequest(t, server.NewServerCardHandler(testServerCard()), method, nil)
		assert.Equal(t, http.StatusMethodNotAllowed, rec.Code, method)
		assert.Equal(t, "GET, HEAD, OPTIONS", rec.Header().Get("Allow"), method)
	}
}

func TestStreamableHTTPServer_WithServerCard_ServeHTTP(t *testing.T) {
	httpSrv := server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"),
		server.WithServerCard(testServerCard()),
	)
	ts := httptest.NewServer(httpSrv)
	defer ts.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/mcp/server-card", nil)
	require.NoError(t, err)
	req.Header.Set("Accept", mcp.ServerCardMediaType)
	req.Header.Set("Origin", "https://client.example")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, mcp.ServerCardMediaType, resp.Header.Get("Content-Type"))
	assert.Equal(t, "*", resp.Header.Get("Access-Control-Allow-Origin"))
	var got mcp.ServerCard
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
	assert.Equal(t, "io.github.example/test-server", got.Name)
}

func TestStreamableHTTPServer_WithServerCard_FollowsEndpointPath(t *testing.T) {
	httpSrv := server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"),
		server.WithServerCard(testServerCard()),
		server.WithEndpointPath("/api/mcp"),
	)
	ts := httptest.NewServer(httpSrv)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/mcp/server-card")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, mcp.ServerCardMediaType, resp.Header.Get("Content-Type"))

	resp, err = http.Get(ts.URL + "/mcp/server-card")
	require.NoError(t, err)
	resp.Body.Close()
	assert.NotEqual(t, mcp.ServerCardMediaType, resp.Header.Get("Content-Type"),
		"the card follows the endpoint path, so the default path serves none")
}

func TestStreamableHTTPServer_WithServerCard_IgnoresConfiguredCORS(t *testing.T) {
	httpSrv := server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"),
		server.WithServerCard(testServerCard()),
		server.WithStreamableHTTPCORS(server.WithCORSAllowedOrigins("https://app.example")),
	)
	ts := httptest.NewServer(httpSrv)
	defer ts.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodOptions, ts.URL+"/mcp/server-card", nil)
	require.NoError(t, err)
	req.Header.Set("Origin", "https://other.example")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "if-none-match")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, "*", resp.Header.Get("Access-Control-Allow-Origin"),
		"a card is readable from any origin, whatever the endpoint's own CORS settings")
}

func TestStreamableHTTPServer_WithServerCard_DoesNotInterfereWithMCP(t *testing.T) {
	httpSrv := server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"),
		server.WithServerCard(testServerCard()),
	)
	ts := httptest.NewServer(httpSrv)
	defer ts.Close()

	body := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/mcp", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"serverInfo"`)
}

func TestStreamableHTTPServer_WithoutServerCard_NoCardServed(t *testing.T) {
	ts := httptest.NewServer(server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0")))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/mcp/server-card")
	require.NoError(t, err)
	resp.Body.Close()
	assert.NotEqual(t, mcp.ServerCardMediaType, resp.Header.Get("Content-Type"))
}

func TestStreamableHTTPServer_WithServerCard_Start(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())

	httpSrv := server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"),
		server.WithServerCard(testServerCard()),
	)
	done := make(chan error, 1)
	go func() { done <- httpSrv.Start(addr) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				t.Logf("Start returned: %v", err)
			}
		case <-time.After(2 * time.Second):
		}
	})

	var resp *http.Response
	require.Eventually(t, func() bool {
		r, err := http.Get("http://" + addr + "/mcp/server-card")
		if err != nil {
			return false
		}
		resp = r
		return true
	}, 2*time.Second, 20*time.Millisecond)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, mcp.ServerCardMediaType, resp.Header.Get("Content-Type"))
}
