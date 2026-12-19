//go:build !android

package ripgrep

import _ "embed"

//go:embed linux_amd64.gz
var archive []byte

const digest = "e62198eb19b136b88c330af83647b5a962cb99b6b1f066758568f12de1974849"
