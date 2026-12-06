package plugins

// Shared media helpers used by several commands: pulling bytes out of the
// current or replied message, and human-readable sizes.

import (
	"fmt"
)

// maxUploadBytes caps a single media payload that gets pushed to an external
// store (and the group topic image).
const maxUploadBytes = 25 << 20

// mediaFromContext pulls bytes from the current message, or from the replied
// message when the command itself carries no media.
func mediaFromContext(c *Ctx) ([]byte, string, error) {
	if data, mime, err := c.DownloadCurrentMedia(); err == nil && len(data) > 0 {
		return data, mime, nil
	}
	if data, mime, err := c.DownloadQuotedMedia(); err == nil && len(data) > 0 {
		return data, mime, nil
	}
	return nil, "", fmt.Errorf("no media")
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
