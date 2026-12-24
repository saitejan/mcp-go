package client

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestFetchServerCard(t *testing.T) {
	card := mcp.ServerCard{
		Name:        "io.github.example/weather",
		Version:     "2.0.0",
		Description: "Weather forecasts",
		Remotes: []mcp.ServerCardRemote{{
			Type:                      mcp.ServerCardRemoteStreamableHTTP,
			URL:                       "https://weather.example.com/mcp",
			SupportedProtocolVersions: []string{"2026-07-28"},
		}},
	}
	httpSrv := server.NewStreamableHTTPServer(server.NewMCPServer("weather", "2.0.0"), server.WithServerCard(card))
	var gotAccept string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		httpSrv.ServeHTTP(w, r)
	}))
	defer ts.Close()

	cardURL, err := mcp.ServerCardURL(ts.URL + "/mcp")
	require.NoError(t, err)
	got, err := FetchServerCard(t.Context(), ts.Client(), cardURL)
	require.NoError(t, err)

	assert.Equal(t, mcp.ServerCardMediaType, gotAccept)
	assert.Equal(t, mcp.ServerCardSchemaURL, got.Schema)
	assert.Equal(t, card.Name, got.Name)
	assert.Equal(t, card.Remotes, got.Remotes)
}

func TestFetchServerCard_Errors(t *testing.T) {
	valid := `{"$schema":"` + mcp.ServerCardSchemaURL + `","name":"io.example/x","version":"1.0.0","description":"x"}`
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
		invalidCard bool
		wantErr     string
	}{
		{name: "not found", status: http.StatusNotFound, contentType: "text/plain", body: "no", wantErr: "unexpected status 404"},
		{name: "html page", status: http.StatusOK, contentType: "text/html", body: "<html></html>", invalidCard: true, wantErr: "content type"},
		{name: "not json", status: http.StatusOK, contentType: mcp.ServerCardMediaType, body: "{", invalidCard: true},
		{name: "fails validation", status: http.StatusOK, contentType: "application/json", body: `{"name":"x"}`, invalidCard: true, wantErr: "$schema"},
		{name: "too large", status: http.StatusOK, contentType: mcp.ServerCardMediaType, body: valid + strings.Repeat(" ", 1<<20), invalidCard: true, wantErr: "exceeds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer ts.Close()

			got, err := FetchServerCard(t.Context(), nil, ts.URL+"/mcp/server-card")
			require.Error(t, err)
			assert.Nil(t, got)
			assert.Equal(t, tt.invalidCard, errors.Is(err, ErrInvalidServerCard))
			if tt.wantErr != "" {
				assert.Contains(t, err.Error(), tt.wantErr)
			}
		})
	}
}

func TestFetchServerCard_AcceptsJSONWithParameters(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"$schema":"` + mcp.ServerCardSchemaURL + `","name":"io.example/x","version":"1.0.0","description":"x"}`))
	}))
	defer ts.Close()

	got, err := FetchServerCard(t.Context(), nil, ts.URL)
	require.NoError(t, err)
	assert.Equal(t, "io.example/x", got.Name)
}
