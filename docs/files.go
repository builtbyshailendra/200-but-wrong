// Package docs holds the page about this program, the page of a running release, and the real results that both use.
package docs

import "embed"

//go:embed *.html *.js *.css *.woff2 *.txt
var Files embed.FS
