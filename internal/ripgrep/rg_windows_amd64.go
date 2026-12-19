package ripgrep

import _ "embed"

//go:embed windows_amd64.gz
var archive []byte

const digest = "14231169855ec5205cf5a1b6f1db358ff4aed4247c86b69ce8aae647c77f6680"
