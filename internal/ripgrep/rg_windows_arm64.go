package ripgrep

import _ "embed"

//go:embed windows_arm64.gz
var archive []byte

const digest = "d33a29a9ef03c9f4c03be9e8d88498e6e2d2e566d64cdbdef97f9afc8f13120c"
