.PHONY: run test vet build controls check-server-deps e2e mobile mobile-apk mobile-gate

DESKTOP_BINARY := .mygo/run/GCode
ifeq ($(OS),Windows_NT)
DESKTOP_BINARY := $(DESKTOP_BINARY).exe
endif

run:
	go build -o "$(DESKTOP_BINARY)" ./cmd/gcode
	"$(DESKTOP_BINARY)"
test:
	go test ./... -timeout 30m
vet:
	go vet ./...
	go tool mygo vet .
build:
	go tool mygo build
controls:
	go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls)'
check-server-deps:
	go run scripts/check-server-deps.go
e2e:
	go run ./scripts/desktop-e2e
mobile:
	go build -o .mygo/run/mobile ./mobile
mobile-apk:
	go tool mygo build -platform android/arm64 ./mobile
mobile-gate: export GOFLAGS := -tags=framegate
mobile-gate:
	go tool mygo build -platform android/arm64 ./scripts/mobile-frame-gate
	go run ./scripts/mobile-frame-gate
