// Package deploy carries the manifests and scripts of this Fluyo version, so the fluyo binary
// fixes the digest of every engine it installs. It lives inside deploy/ because go:embed cannot
// reach a parent directory.
package deploy

import "embed"

// Files holds the scripts and manifests, with the paths they have in deploy/.
//
//go:embed *.sh *.yaml */*.yaml
var Files embed.FS
