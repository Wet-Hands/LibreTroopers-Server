// Package schemas embeds the JSON Schemas that define data formats
// shared with the client and launcher. They live here until a shared
// protocol repository exists.
package schemas

import "embed"

// Ruleset holds the ruleset schemas, under ruleset/v1/.
//
//go:embed ruleset/v1/*.schema.json
var Ruleset embed.FS
