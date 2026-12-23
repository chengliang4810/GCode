package fastsh

import _ "embed"

//go:embed windows_amd64.gz
var archive []byte

const digest = "a92f2a183a86d854e6815aa475f57acfbc58223f5edf2ce3268e3db0db8f04ba"
