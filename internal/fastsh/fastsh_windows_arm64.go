package fastsh

import _ "embed"

//go:embed windows_arm64.gz
var archive []byte

const digest = "d091b29a552006187f960e8538b0efefa9b405bb97e65cab781e5dd27948df50"
