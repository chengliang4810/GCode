//go:build !ios

package ripgrep

import _ "embed"

//go:embed darwin_arm64.gz
var archive []byte

const digest = "a326a1fb48074202e9ad41e4cd1e389eeea372c8c6f7d7e80da81176d5d9430e"
