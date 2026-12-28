.PHONY: run test vet build controls architecture e2e mobile mobile-apk mobile-ios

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
architecture:
	go test -count=1 ./scripts/architecture
e2e:
	go run ./scripts/desktop-e2e
mobile: mobile-apk
mobile-apk:
	mkdir -p android-native/app/libs
	gomobile bind -target=android/arm64 -androidapi 28 -o android-native/app/libs/hostkit.aar ./hostkit
	cd android-native && sh gradlew :app:assembleDebug
mobile-ios:
	gomobile bind -target=ios,iossimulator -iosversion 17.0 -o ios-native/Hostkit.xcframework ./hostkit
	cd ios-native && xcodegen generate
