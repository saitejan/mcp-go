package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validServerCard() ServerCard {
	return ServerCard{
		Schema:      ServerCardSchemaURL,
		Name:        "io.github.example/weather",
		Version:     "1.4.0",
		Description: "Current weather and forecasts for any city",
		Remotes: []ServerCardRemote{{
			Type:                      ServerCardRemoteStreamableHTTP,
			URL:                       "https://weather.example.com/mcp",
			SupportedProtocolVersions: []string{"2026-07-28", "2025-11-25"},
		}},
	}
}

func TestServerCardValidate(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(c *ServerCard)
		wantErr []string
	}{
		{name: "minimal card", edit: func(c *ServerCard) { c.Remotes = nil }},
		{name: "full card", edit: func(c *ServerCard) {
			c.Title = "Weather"
			c.WebsiteURL = "https://example.com/weather"
			c.Repository = &ServerCardRepository{URL: "https://github.com/example/weather", Source: "github", Subfolder: "cmd/server"}
			c.Icons = []Icon{{Src: "https://example.com/icon.png", MIMEType: "image/png"}}
			c.Remotes = append(c.Remotes, ServerCardRemote{
				Type: ServerCardRemoteSSE,
				URL:  "{base_url}/sse",
				Headers: []ServerCardKeyValueInput{{
					Name:            "Authorization",
					ServerCardInput: ServerCardInput{IsRequired: true, IsSecret: true, Value: "Bearer {token}"},
					Variables:       map[string]ServerCardInput{"token": {Format: ServerCardInputFormatString, IsSecret: true}},
				}},
				Variables:      map[string]ServerCardInput{"base_url": {Default: "https://weather.example.com", Choices: []string{"https://weather.example.com"}}},
				ExtensionsInfo: map[string]map[string]any{"io.modelcontextprotocol/events": {"keys": []any{"k1"}}},
			})
			c.Meta = map[string]any{"com.example/tier": "free"}
		}},
		{name: "prerelease with x is an exact version", edit: func(c *ServerCard) { c.Version = "1.0.0-rc.x" }},
		{name: "wrong schema", edit: func(c *ServerCard) { c.Schema = "https://example.com/schema.json" }, wantErr: []string{"$schema"}},
		{name: "empty schema", edit: func(c *ServerCard) { c.Schema = "" }, wantErr: []string{"$schema"}},
		{name: "name without slash", edit: func(c *ServerCard) { c.Name = "weather" }, wantErr: []string{"reverse-DNS"}},
		{name: "name with two slashes", edit: func(c *ServerCard) { c.Name = "io.github/example/weather" }, wantErr: []string{"reverse-DNS"}},
		{name: "name too long", edit: func(c *ServerCard) { c.Name = "io.example/" + strings.Repeat("a", 190) }, wantErr: []string{"3 to 200"}},
		{name: "empty version", edit: func(c *ServerCard) { c.Version = "" }, wantErr: []string{"version is required"}},
		{name: "caret range", edit: func(c *ServerCard) { c.Version = "^1.2.3" }, wantErr: []string{"range"}},
		{name: "tilde range", edit: func(c *ServerCard) { c.Version = "~1.2.3" }, wantErr: []string{"range"}},
		{name: "comparison range", edit: func(c *ServerCard) { c.Version = ">=1.2.3" }, wantErr: []string{"range"}},
		{name: "x range", edit: func(c *ServerCard) { c.Version = "1.x" }, wantErr: []string{"range"}},
		{name: "star range", edit: func(c *ServerCard) { c.Version = "1.*" }, wantErr: []string{"range"}},
		{name: "version too long", edit: func(c *ServerCard) { c.Version = strings.Repeat("1", 256) }, wantErr: []string{"at most 255"}},
		{name: "empty description", edit: func(c *ServerCard) { c.Description = "" }, wantErr: []string{"description"}},
		{name: "description too long", edit: func(c *ServerCard) { c.Description = strings.Repeat("d", 101) }, wantErr: []string{"description"}},
		{name: "title too long", edit: func(c *ServerCard) { c.Title = strings.Repeat("t", 101) }, wantErr: []string{"title"}},
		{name: "relative website", edit: func(c *ServerCard) { c.WebsiteURL = "/docs" }, wantErr: []string{"websiteUrl"}},
		{name: "repository without source", edit: func(c *ServerCard) {
			c.Repository = &ServerCardRepository{URL: "https://github.com/example/weather"}
		}, wantErr: []string{"repository.source"}},
		{name: "bad remote type", edit: func(c *ServerCard) { c.Remotes[0].Type = "websocket" }, wantErr: []string{"remotes[0].type"}},
		{name: "bad remote url", edit: func(c *ServerCard) { c.Remotes[0].URL = "weather.example.com/mcp" }, wantErr: []string{"remotes[0].url"}},
		{name: "header without name", edit: func(c *ServerCard) {
			c.Remotes[0].Headers = []ServerCardKeyValueInput{{ServerCardInput: ServerCardInput{Value: "x"}}}
		}, wantErr: []string{"headers[0].name"}},
		{name: "bad input format", edit: func(c *ServerCard) {
			c.Remotes[0].Variables = map[string]ServerCardInput{"region": {Format: "enum"}}
		}, wantErr: []string{`variables["region"].format`}},
		{name: "extension key without prefix", edit: func(c *ServerCard) {
			c.Remotes[0].ExtensionsInfo = map[string]map[string]any{"events": {}}
		}, wantErr: []string{"extensionsInfo"}},
		{name: "every problem reported", edit: func(c *ServerCard) {
			c.Name = "weather"
			c.Description = ""
			c.Remotes[0].Type = "ws"
		}, wantErr: []string{"reverse-DNS", "description", "remotes[0].type"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := validServerCard()
			tt.edit(&card)
			err := card.Validate()
			if len(tt.wantErr) == 0 {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			for _, want := range tt.wantErr {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}

func TestServerCardJSON(t *testing.T) {
	card := validServerCard()
	card.Remotes[0].Headers = []ServerCardKeyValueInput{{
		Name:            "X-API-Key",
		ServerCardInput: ServerCardInput{IsRequired: true, IsSecret: true},
	}}
	card.Meta = map[string]any{"com.example/tier": "free"}

	data, err := json.Marshal(card)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Equal(t, ServerCardSchemaURL, raw["$schema"])
	assert.Equal(t, map[string]any{"com.example/tier": "free"}, raw["_meta"])
	assert.NotContains(t, raw, "title", "empty optional fields are omitted")
	assert.NotContains(t, raw, "repository")

	remote := raw["remotes"].([]any)[0].(map[string]any)
	assert.Equal(t, "streamable-http", remote["type"])
	assert.Equal(t, []any{"2026-07-28", "2025-11-25"}, remote["supportedProtocolVersions"])
	header := remote["headers"].([]any)[0].(map[string]any)
	assert.Equal(t, map[string]any{"name": "X-API-Key", "isRequired": true, "isSecret": true}, header,
		"the embedded input's fields sit beside name")

	var back ServerCard
	require.NoError(t, json.Unmarshal(data, &back))
	assert.Equal(t, card, back)
}

func TestServerCardURL(t *testing.T) {
	tests := []struct {
		endpoint string
		want     string
		wantErr  bool
	}{
		{endpoint: "https://example.com/mcp", want: "https://example.com/mcp/server-card"},
		{endpoint: "https://example.com/mcp/", want: "https://example.com/mcp/server-card"},
		{endpoint: "https://example.com", want: "https://example.com/server-card"},
		{endpoint: "http://127.0.0.1:3000/mcp?tenant=a#top", want: "http://127.0.0.1:3000/mcp/server-card"},
		{endpoint: "https://example.com/a%2Fb/mcp", want: "https://example.com/a%2Fb/mcp/server-card"},
		{endpoint: "ws://example.com/mcp", wantErr: true},
		{endpoint: "/mcp", wantErr: true},
		{endpoint: "https://exa mple.com/mcp", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.endpoint, func(t *testing.T) {
			got, err := ServerCardURL(tt.endpoint)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
