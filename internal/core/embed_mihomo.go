//go:build stealth && mihomo_embed

package core

import _ "embed"

const hasEmbeddedBinary = true

// The packager provides this file via a per-build Go overlay. A Privacy build
// without that overlay cannot use the mihomo_embed tag.
//
//go:embed mihomo-payload.gz
var embeddedMihomo string
