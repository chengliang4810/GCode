package contracts

import (
	"crypto/rand"
	"strings"
)

func NewID(prefix string) string { return prefix + "-" + strings.ToLower(rand.Text()) }
