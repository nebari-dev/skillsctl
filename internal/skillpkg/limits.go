package skillpkg

// Limits caps the size and shape of a skill tarball. Zero values mean unlimited.
type Limits struct {
	MaxPackedBytes int64 // compressed tarball size
	MaxTotalBytes  int64 // sum of uncompressed file sizes
	MaxFiles       int   // file count, and separately the directory count
	MaxFileBytes   int64 // largest single uncompressed file
}

// DefaultLimits returns the built-in defaults used when the server has not
// configured limits and the CLI cannot reach GET /limits.
func DefaultLimits() Limits {
	return Limits{
		MaxPackedBytes: 5 * 1024 * 1024,
		MaxTotalBytes:  20 * 1024 * 1024,
		MaxFiles:       100,
		MaxFileBytes:   1024 * 1024,
	}
}

// ceilings are the highest limits the CLI accepts from a registry.
var ceilings = Limits{
	MaxPackedBytes: MaxDownloadBytes,
	MaxTotalBytes:  200 * 1024 * 1024,
	MaxFiles:       1000,
	MaxFileBytes:   50 * 1024 * 1024,
}

// MaxDownloadBytes is the largest packed skill the CLI downloads.
const MaxDownloadBytes = 50 * 1024 * 1024

// Clamp returns l with every limit that is unlimited or above the CLI's ceiling
// set to the ceiling. The CLI uses it so that a registry cannot turn its limits
// off.
func (l Limits) Clamp() Limits {
	return Limits{
		MaxPackedBytes: clamp(l.MaxPackedBytes, ceilings.MaxPackedBytes),
		MaxTotalBytes:  clamp(l.MaxTotalBytes, ceilings.MaxTotalBytes),
		MaxFiles:       clamp(l.MaxFiles, ceilings.MaxFiles),
		MaxFileBytes:   clamp(l.MaxFileBytes, ceilings.MaxFileBytes),
	}
}

func clamp[T int | int64](value, ceiling T) T {
	if value <= 0 {
		return ceiling
	}
	return min(value, ceiling)
}
