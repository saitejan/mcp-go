package mcp

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ExtensionServerCard is the extension identifier for MCP Server Cards
// (SEP-2127), a static metadata document that describes a remote MCP server
// before a client connects to it.
//
// See https://github.com/modelcontextprotocol/ext-server-card.
const ExtensionServerCard = "io.modelcontextprotocol/server-card"

// ServerCardSchemaURL is the value of the $schema field of a v1 Server Card.
const ServerCardSchemaURL = "https://static.modelcontextprotocol.io/schemas/v1/server-card.schema.json"

// ServerCardMediaType is the media type a Server Card is served with, and the
// type a client puts in its Accept header when it fetches one.
const ServerCardMediaType = "application/mcp-server-card+json"

// ServerCardPathSegment is the path segment that MCP reserves for a Server
// Card under a Streamable HTTP endpoint: GET <streamable-http-url>/server-card.
const ServerCardPathSegment = "server-card"

// Remote transport types allowed in a Server Card.
const (
	ServerCardRemoteStreamableHTTP = "streamable-http"
	ServerCardRemoteSSE            = "sse"
)

// Input formats allowed for a Server Card input.
const (
	ServerCardInputFormatString   = "string"
	ServerCardInputFormatNumber   = "number"
	ServerCardInputFormatBoolean  = "boolean"
	ServerCardInputFormatFilepath = "filepath"
)

// ServerCard is a v1 MCP Server Card (SEP-2127). It describes what a client
// needs to discover and connect to a remote server: identity, transport and
// protocol versions. It does not list tools, resources or prompts.
//
// The fields of a card are advisory. They should agree with the server's
// server/discover response, and clients must not rely on them for security
// decisions.
type ServerCard struct {
	// Schema is the JSON Schema URI the card conforms to. It must be
	// ServerCardSchemaURL; servers that serve a card with an empty Schema
	// fill it in.
	Schema string `json:"$schema"`
	// Name is the server name in reverse-DNS form with exactly one slash,
	// for example "io.github.example/weather".
	Name string `json:"name"`
	// Version is the server version. It should follow semantic versioning;
	// version ranges are not allowed.
	Version string `json:"version"`
	// Description says what the server does, in 1 to 100 characters.
	Description string `json:"description"`
	// Title is an optional display name, in 1 to 100 characters.
	Title string `json:"title,omitempty"`
	// WebsiteURL is an optional link to the server's homepage or docs.
	WebsiteURL string `json:"websiteUrl,omitempty"`
	// Repository optionally points to the server's source code.
	Repository *ServerCardRepository `json:"repository,omitempty"`
	// Icons are optional icons a client can show in its interface.
	Icons []Icon `json:"icons,omitempty"`
	// Remotes describe the HTTP endpoints the server can be reached at.
	Remotes []ServerCardRemote `json:"remotes,omitempty"`
	// Meta holds extension metadata under reverse-DNS keys.
	Meta map[string]any `json:"_meta,omitempty"`
}

// ServerCardRepository describes where a server's source code lives.
type ServerCardRepository struct {
	// URL is the repository URL, for browsing and cloning.
	URL string `json:"url"`
	// Source names the hosting service, for example "github".
	Source string `json:"source"`
	// Subfolder is an optional relative path to the server inside the
	// repository.
	Subfolder string `json:"subfolder,omitempty"`
	// ID is an optional stable identifier assigned by the hosting service.
	ID string `json:"id,omitempty"`
}

// ServerCardRemote describes one HTTP endpoint of a server.
type ServerCardRemote struct {
	// Type is the transport: ServerCardRemoteStreamableHTTP or
	// ServerCardRemoteSSE.
	Type string `json:"type"`
	// URL is the endpoint URL. It starts with http://, https:// or a
	// {variable} that is filled in from Variables.
	URL string `json:"url"`
	// Headers are HTTP headers the client is asked or allowed to send.
	Headers []ServerCardKeyValueInput `json:"headers,omitempty"`
	// Variables define the {variables} used in URL and header values.
	Variables map[string]ServerCardInput `json:"variables,omitempty"`
	// SupportedProtocolVersions lists the MCP protocol versions this
	// endpoint supports.
	SupportedProtocolVersions []string `json:"supportedProtocolVersions,omitempty"`
	// ExtensionsInfo holds information a client needs about an extension
	// before connecting, keyed by extension identifier. An entry does not
	// mean the extension is supported; that is negotiated at runtime.
	ExtensionsInfo map[string]map[string]any `json:"extensionsInfo,omitempty"`
}

// ServerCardInput describes a value a client supplies or that is preset,
// such as a URL variable or a header value.
type ServerCardInput struct {
	// Description explains the input to the user.
	Description string `json:"description,omitempty"`
	// IsRequired says whether the input must be supplied.
	IsRequired bool `json:"isRequired,omitempty"`
	// IsSecret says whether the input is a secret, such as a token.
	IsSecret bool `json:"isSecret,omitempty"`
	// Format is one of the ServerCardInputFormat constants.
	Format string `json:"format,omitempty"`
	// Default is the default value.
	Default string `json:"default,omitempty"`
	// Placeholder is shown as an example while the user fills the input.
	Placeholder string `json:"placeholder,omitempty"`
	// Value is a preset value that users should not change.
	Value string `json:"value,omitempty"`
	// Choices, when set, are the only allowed values.
	Choices []string `json:"choices,omitempty"`
}

// ServerCardKeyValueInput is a named input, used for HTTP headers.
type ServerCardKeyValueInput struct {
	ServerCardInput
	// Name is the header name.
	Name string `json:"name"`
	// Variables define the {variables} used in Value.
	Variables map[string]ServerCardInput `json:"variables,omitempty"`
}

var (
	serverCardNamePattern      = regexp.MustCompile(`^[a-zA-Z0-9.-]+/[a-zA-Z0-9._-]+$`)
	serverCardRemoteURLPattern = regexp.MustCompile(`^(https?://[^\s]+|\{[a-zA-Z_][a-zA-Z0-9_]*\}[^\s]*)$`)
)

// Validate reports whether the card meets the v1 Server Card schema: the
// required fields, lengths, the name and remote URL patterns, URI fields,
// and the allowed remote types and input formats. It also rejects an empty
// version and a version range such as "^1.2.3" or "1.x", which the schema's
// field description rules out. All problems are returned joined in one
// error.
func (c ServerCard) Validate() error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	if c.Schema != ServerCardSchemaURL {
		add("$schema must be %q, got %q", ServerCardSchemaURL, c.Schema)
	}
	if n := utf8.RuneCountInString(c.Name); n < 3 || n > 200 {
		add("name must be 3 to 200 characters, got %d", n)
	}
	if !serverCardNamePattern.MatchString(c.Name) {
		add("name %q must be reverse-DNS with one slash, like io.github.example/server", c.Name)
	}
	switch n := utf8.RuneCountInString(c.Version); {
	case n == 0:
		add("version is required")
	case n > 255:
		add("version must be at most 255 characters, got %d", n)
	case isServerCardVersionRange(c.Version):
		add("version %q is a range; use an exact version", c.Version)
	}
	if n := utf8.RuneCountInString(c.Description); n < 1 || n > 100 {
		add("description must be 1 to 100 characters, got %d", n)
	}
	if c.Title != "" && utf8.RuneCountInString(c.Title) > 100 {
		add("title must be at most 100 characters")
	}
	if c.WebsiteURL != "" && !isAbsoluteURI(c.WebsiteURL) {
		add("websiteUrl %q is not an absolute URI", c.WebsiteURL)
	}
	if r := c.Repository; r != nil {
		if !isAbsoluteURI(r.URL) {
			add("repository.url %q is not an absolute URI", r.URL)
		}
		if r.Source == "" {
			add("repository.source is required")
		}
	}
	for i, icon := range c.Icons {
		if !isAbsoluteURI(icon.Src) {
			add("icons[%d].src %q is not an absolute URI", i, icon.Src)
		}
	}
	for i, r := range c.Remotes {
		if r.Type != ServerCardRemoteStreamableHTTP && r.Type != ServerCardRemoteSSE {
			add("remotes[%d].type must be %q or %q, got %q", i, ServerCardRemoteStreamableHTTP, ServerCardRemoteSSE, r.Type)
		}
		if !serverCardRemoteURLPattern.MatchString(r.URL) {
			add("remotes[%d].url %q must start with http://, https:// or a {variable}", i, r.URL)
		}
		for j, h := range r.Headers {
			if h.Name == "" {
				add("remotes[%d].headers[%d].name is required", i, j)
			}
			validateServerCardInput(fmt.Sprintf("remotes[%d].headers[%d]", i, j), h.ServerCardInput, add)
			for k, v := range h.Variables {
				validateServerCardInput(fmt.Sprintf("remotes[%d].headers[%d].variables[%q]", i, j, k), v, add)
			}
		}
		for k, v := range r.Variables {
			validateServerCardInput(fmt.Sprintf("remotes[%d].variables[%q]", i, k), v, add)
		}
		for k := range r.ExtensionsInfo {
			if !strings.Contains(k, "/") {
				add("remotes[%d].extensionsInfo key %q needs a prefix, like com.example/name", i, k)
			}
		}
	}
	return errors.Join(errs...)
}

// isServerCardVersionRange reports whether v looks like a version range
// (^1.2.3, ~1.2.3, >=1.2.3, 1.x, 1.*, 1 - 2, 1 || 2) rather than one version.
// Only the part before any pre-release or build suffix is checked for x and
// *, so "1.0.0-rc.x" is still an exact version.
func isServerCardVersionRange(v string) bool {
	if strings.ContainsAny(v[:1], "^~<>=") || strings.Contains(v, " - ") || strings.Contains(v, "||") {
		return true
	}
	core, _, _ := strings.Cut(v, "-")
	core, _, _ = strings.Cut(core, "+")
	for part := range strings.SplitSeq(core, ".") {
		if part == "x" || part == "X" || part == "*" {
			return true
		}
	}
	return false
}

func validateServerCardInput(where string, in ServerCardInput, add func(string, ...any)) {
	switch in.Format {
	case "", ServerCardInputFormatString, ServerCardInputFormatNumber,
		ServerCardInputFormatBoolean, ServerCardInputFormatFilepath:
	default:
		add("%s.format %q is not one of string, number, boolean, filepath", where, in.Format)
	}
}

func isAbsoluteURI(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme != ""
}

// ServerCardURL returns the reserved Server Card location for a Streamable
// HTTP endpoint URL: the endpoint path gains one "server-card" segment, and
// any query or fragment is dropped. For "https://example.com/mcp" it returns
// "https://example.com/mcp/server-card".
func ServerCardURL(endpointURL string) (string, error) {
	u, err := url.Parse(endpointURL)
	if err != nil {
		return "", fmt.Errorf("parse endpoint URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("endpoint URL %q must use http or https", endpointURL)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + ServerCardPathSegment
	if u.RawPath != "" {
		u.RawPath = strings.TrimRight(u.RawPath, "/") + "/" + ServerCardPathSegment
	}
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String(), nil
}
