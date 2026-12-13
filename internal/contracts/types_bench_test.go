package contracts

import (
	"strings"
	"testing"
)

func BenchmarkSetInitialTitle(b *testing.B) {
	text := strings.Repeat("x", 2<<20)
	for b.Loop() {
		session := Session{TitlePlaceholder: true}
		session.SetInitialTitle(text)
	}
}
