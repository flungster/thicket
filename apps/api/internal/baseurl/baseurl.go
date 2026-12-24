// Package baseurl derives the workspace's public base URL for the links
// Thicket hands out: invite signup links and share links derived it
// identically, so the derivation lives here once (M4 review).
package baseurl

import (
	"context"
	"strings"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
)

// For returns the base URL without a trailing slash: the configured
// THICKET_BASE_URL when set, otherwise the request carried by ctx's own
// scheme and host through trusted proxies (specs/configuration.md §1.1).
func For(ctx context.Context, configured string) string {
	if base := strings.TrimRight(configured, "/"); base != "" {
		return base
	}
	r := httpx.RequestFrom(ctx)
	scheme := "http"
	if auth.RequestIsHTTPS(r, httpx.FromTrustedProxy(r.Context())) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
