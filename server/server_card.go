package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// ServerCardPath returns the path MCP reserves for the Server Card of a
// Streamable HTTP endpoint (SEP-2127): the endpoint path with one
// "server-card" segment added. For "/mcp" it returns "/mcp/server-card".
func ServerCardPath(endpointPath string) string {
	return "/" + strings.Trim(strings.Trim(endpointPath, "/")+"/"+mcp.ServerCardPathSegment, "/")
}

// NewServerCardHandler returns an http.Handler that serves card as an MCP
// Server Card (SEP-2127). An empty card.Schema is set to
// mcp.ServerCardSchemaURL. The card is not validated here; call
// card.Validate first if it is not a constant.
//
// The handler follows the Server Card discovery rules:
//   - GET and HEAD answer 200 with Content-Type
//     application/mcp-server-card+json, Cache-Control: public, max-age=3600
//     and a strong ETag computed from the body.
//   - A GET or HEAD whose If-None-Match matches the ETag answers 304.
//   - OPTIONS (CORS preflight) answers 204.
//   - Any other method answers 405 with an Allow header.
//
// Every response allows any origin (Access-Control-Allow-Origin: *), allows
// the Content-Type and If-None-Match request headers and exposes ETag, so
// browser-based clients can fetch and revalidate the card cross-origin. The
// card is public by design; put nothing in it that needs authorization.
//
// Mount it at ServerCardPath of the endpoint path when routing yourself:
//
//	mux := http.NewServeMux()
//	mux.Handle("/mcp", mcpHandler)
//	mux.Handle(server.ServerCardPath("/mcp"), server.NewServerCardHandler(card))
func NewServerCardHandler(card mcp.ServerCard) http.Handler {
	if card.Schema == "" {
		card.Schema = mcp.ServerCardSchemaURL
	}
	// Marshal once so every request serves identical bytes under one ETag.
	body, marshalErr := json.Marshal(card)
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type, If-None-Match")
		h.Set("Access-Control-Expose-Headers", "ETag")

		switch r.Method {
		case http.MethodOptions:
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodGet, http.MethodHead:
		default:
			h.Set("Allow", "GET, HEAD, OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if marshalErr != nil {
			http.Error(w, "failed to marshal server card", http.StatusInternalServerError)
			return
		}

		h.Set("Cache-Control", "public, max-age=3600")
		h.Set("ETag", etag)
		if etagMatches(r.Header.Values("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Type", mcp.ServerCardMediaType)
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(body)
	})
}

// etagMatches applies the weak comparison of RFC 9110 §13.1.2 for
// If-None-Match: "*" or any listed tag equal to etag, ignoring W/.
func etagMatches(ifNoneMatch []string, etag string) bool {
	for _, line := range ifNoneMatch {
		for tag := range strings.SplitSeq(line, ",") {
			tag = strings.TrimSpace(tag)
			if tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
				return true
			}
		}
	}
	return false
}

// WithServerCard serves card as the endpoint's MCP Server Card (SEP-2127)
// at the reserved location, ServerCardPath of the endpoint path (by default
// "/mcp/server-card"). See NewServerCardHandler for how it is served.
//
// The card is served both when the server is started with Start and when
// the server is used as an http.Handler and receives a request for that
// path. With a router that matches /mcp exactly, mount
// NewServerCardHandler on the card path yourself, or set WithEndpointPath
// to the path the handler is mounted at and route the card path to it too.
//
// The card is answered before the CORS settings of WithStreamableHTTPCORS
// apply, because a card must be readable from any origin.
func WithServerCard(card mcp.ServerCard) StreamableHTTPOption {
	return func(s *StreamableHTTPServer) {
		s.serverCardHandler = NewServerCardHandler(card)
	}
}
