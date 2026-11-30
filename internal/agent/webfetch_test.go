package agent

import (
	"strings"
	"testing"
)

func TestHTMLToTextKeepsOriginalByteOffsets(t *testing.T) {
	for _, tc := range []struct{ name, prefix string }{
		{"invalid UTF8", strings.Repeat(string([]byte{0xff}), 24)},
		{"unicode case length", strings.Repeat("İK", 24)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := htmlToText(tc.prefix + "<ScRiPt>hidden</sCrIpT><style>secret</style><p>after</p>")
			if !strings.HasPrefix(got, tc.prefix) || !strings.HasSuffix(got, "after") || strings.Contains(got, "hidden") || strings.Contains(got, "secret") {
				t.Fatalf("lost prose or exposed hidden content: %q", got)
			}
		})
	}
}
