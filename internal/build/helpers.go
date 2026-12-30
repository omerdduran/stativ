package build

import (
	"html/template"
	"os"
	"strconv"
	"strings"
	"time"
)

// renderTrustedHTML marks the operator-supplied -footer fragment as trusted
// HTML. This is the deliberate trusted HTML boundary documented in SECURITY.md.
func renderTrustedHTML(b []byte) template.HTML {
	return template.HTML(b)
}

// resolveGenerationTime returns the site generation timestamp. It is separate
// from the binary's own compilation date (VersionInfo.Date, used only by
// --version). SOURCE_DATE_EPOCH takes precedence for reproducible builds;
// otherwise the build session start time is used.
func resolveGenerationTime(now time.Time) time.Time {
	if s := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH")); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return time.Unix(n, 0).UTC()
		}
	}
	if now.IsZero() {
		now = time.Now()
	}
	return now.UTC()
}
