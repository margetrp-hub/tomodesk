//go:build !ohlao

package main

import "embed"

// OSS edition does not redistribute third-party skill bundles inside the binary;
// users install upstream skills on demand via live Anthropic / OpenAI / Workshop feeds.
var addonsFS embed.FS

var addonCatalog = []addonPack{}
