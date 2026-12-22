// Package csp embeds both catalogs so a populated server can upgrade without trainer files.
package csp

import "embed"

// SquanGo, Matt's Preset, after all 90 cards have been traced. The moves are
// in the formula's own grip. Each setup is its unrotated inverse.
//
//go:embed algs_info.json algsets_info.json groups_info.json scrambles.json legacy.json
var Files embed.FS
