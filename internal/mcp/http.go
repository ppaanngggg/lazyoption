package mcpserver

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
)

// NewHTTPHandler returns a Streamable HTTP handler for /mcp.
func NewHTTPHandler(svc *app.Service) http.Handler {
	server := NewServer(svc)
	return mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{})
}
