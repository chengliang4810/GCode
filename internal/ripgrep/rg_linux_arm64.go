//go:build !android

package ripgrep

import _ "embed"

//go:embed linux_arm64.gz
var archive []byte

const digest = "c14cdb389f34e504d69e386cfc67d5c5d9a730a990de03ca6910b2a15e30386a"
