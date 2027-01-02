module gcode

go 1.27.5

require (
	github.com/MoeForge/moego v0.1.0-alpha.6
	github.com/caelyreth/untie v0.5.3
	github.com/dlclark/regexp2 v1.12.0
	github.com/egoist/mygo v1.0.0-beta.20
	github.com/fyne-io/image v0.1.1
	github.com/go-text/typesetting v0.3.5
	github.com/kbinani/screenshot v0.0.0-20250624051815-089614a94018
	github.com/lxn/win v0.0.0-20210218163916-a377121e959e
	github.com/pmezard/go-difflib v1.0.0
	github.com/robfig/cron/v3 v3.0.1
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/crypto v0.62.0
	golang.org/x/image v0.49.0
	golang.org/x/mobile v0.0.0-20261210021432-8278c22f72ca
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
	golang.org/x/text v0.45.0
	golang.org/x/time v0.14.0
)

require (
	github.com/ProtonMail/go-crypto v1.5.2 // indirect
	github.com/cloudflare/circl v1.6.5 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/gen2brain/shm v0.1.0 // indirect
	github.com/go-typeset/bidi v0.3.1 // indirect
	github.com/godbus/dbus/v5 v5.1.0 // indirect
	github.com/jezek/xgb v1.1.1 // indirect
	github.com/jsummers/gobmp v0.0.0-20230614200233-a9de23ed2e25 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	github.com/ulikunitz/xz v0.5.18 // indirect
	go.digitalxero.dev/rpm v0.3.4 // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/tools v0.54.0 // indirect
)

replace github.com/egoist/mygo => ./third_party/mygo

tool github.com/egoist/mygo/cmd/mygo
