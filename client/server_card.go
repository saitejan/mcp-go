package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"

	"github.com/mark3labs/mcp-go/mcp"
)

// maxServerCardBytes caps how much of a Server Card response is read.
const maxServerCardBytes = 1 << 20

// ErrInvalidServerCard is returned by FetchServerCard when the response is
// not a valid v1 Server Card. Use errors.Is to check for it.
var ErrInvalidServerCard = errors.New("invalid server card")

// FetchServerCard fetches the MCP Server Card (SEP-2127) at cardURL and
// returns it after checking it with ServerCard.Validate. For a server that
// hosts its card at the reserved location, get cardURL from
// mcp.ServerCardURL(endpointURL). A nil httpClient means
// http.DefaultClient.
//
// The request sends Accept: application/mcp-server-card+json. A response
// other than 200, a Content-Type other than the Server Card media type or
// application/json, a body over 1 MiB, or a card that fails validation is
// an error; the last three wrap ErrInvalidServerCard.
//
// A card is advisory: confirm what it says with server/discover after
// connecting, and do not base security decisions on it.
func FetchServerCard(ctx context.Context, httpClient *http.Client, cardURL string) (*mcp.ServerCard, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cardURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create server card request: %w", err)
	}
	req.Header.Set("Accept", mcp.ServerCardMediaType)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch server card: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch server card: unexpected status %s", resp.Status)
	}
	if mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type")); err != nil ||
		(mediaType != mcp.ServerCardMediaType && mediaType != "application/json") {
		return nil, fmt.Errorf("%w: content type %q", ErrInvalidServerCard, resp.Header.Get("Content-Type"))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxServerCardBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read server card: %w", err)
	}
	if len(body) > maxServerCardBytes {
		return nil, fmt.Errorf("%w: body exceeds %d bytes", ErrInvalidServerCard, maxServerCardBytes)
	}

	var card mcp.ServerCard
	if err := json.Unmarshal(body, &card); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidServerCard, err)
	}
	if err := card.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidServerCard, err)
	}
	return &card, nil
}
