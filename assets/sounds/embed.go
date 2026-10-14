package sounds

import "embed"

// Default contains the bundled theme, independent of the working directory.
//
//go:embed default/*.wav
var Default embed.FS
