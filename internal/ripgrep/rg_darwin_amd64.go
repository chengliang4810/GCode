//go:build !ios

package ripgrep

import _ "embed"

//go:embed darwin_amd64.gz
var archive []byte

const digest = "0c9a0066db0d26b640777db88045b0ccdd58509a746700e43e1c4ff8707a5ed0"
