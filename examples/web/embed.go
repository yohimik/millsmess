// Package web embeds the minimal guest and room example.
package web

import _ "embed"

//go:embed index.html
var Page []byte
