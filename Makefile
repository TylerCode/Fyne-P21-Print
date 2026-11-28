# no_emoji leaves Fyne's bundled EmojiOne font out of the binary; the app
# uses its own Noto Emoji for emoji in text fields instead.
GOTAGS = -tags no_emoji

.PHONY: build run clean deps setup install-deps build-windows winres build-linux build-macos app-macos install-macos build-all

# Default build for current platform
build:
	go build $(GOTAGS) -o nelko-print ./cmd/nelko-print

run: build
	./nelko-print

clean:
	rm -rf nelko-print nelko-print.exe "Nelko P21 Print.app"

deps:
	go mod tidy

# Full setup (install deps + build)
setup:
	./setup.sh

# === Cross-compilation targets ===

# Build for Windows (from Linux). -H=windowsgui: no console window next to
# the app. The icon is embedded when cmd/nelko-print/rsrc_windows_amd64.syso
# exists (make winres, or scripts/build-windows.sh on Windows).
build-windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc \
		go build $(GOTAGS) -ldflags "-H=windowsgui" -o nelko-print.exe ./cmd/nelko-print

# Windows icon and version info, as a .syso the Go linker picks up.
winres:
	go run github.com/tc-hib/go-winres@latest simply --arch amd64 --icon winres/icon.png \
		--manifest none --product-name "Nelko P21 Print" --file-description "Nelko P21 Print" \
		--out cmd/nelko-print/rsrc

# Build for Linux explicitly
build-linux:
	GOOS=linux GOARCH=amd64 go build $(GOTAGS) -o nelko-print ./cmd/nelko-print

# Build for macOS (native build; CGO needed for Fyne, requires Xcode CLI tools)
build-macos:
	CGO_ENABLED=1 go build $(GOTAGS) -o nelko-print ./cmd/nelko-print

# macOS app bundle. Needed for Bluetooth LE: macOS kills the process on the
# first BLE scan unless it runs as an app that declares
# NSBluetoothAlwaysUsageDescription (see cmd/nelko-print/Info.plist).
MACOS_APP = Nelko P21 Print.app
# Signing identity. "-" (ad-hoc) gives every build a new identity, so macOS
# asks for Bluetooth permission again after each rebuild. Set it to a code
# signing certificate in your keychain to keep the permission, e.g.
#   make install-macos MACOS_SIGN_IDENTITY="Nelko Local Signing"
MACOS_SIGN_IDENTITY ?= -
app-macos: build-macos
	rm -rf "$(MACOS_APP)"
	mkdir -p "$(MACOS_APP)/Contents/MacOS" "$(MACOS_APP)/Contents/Resources"
	cp nelko-print "$(MACOS_APP)/Contents/MacOS/nelko-print"
	cp cmd/nelko-print/Info.plist "$(MACOS_APP)/Contents/Info.plist"
	# Finder icon, from the app icon (scripts/render-icon.sh renders that).
	mkdir -p AppIcon.iconset
	for s in 16 32 128 256 512; do \
		sips -z $$s $$s cmd/nelko-print/icon.png --out AppIcon.iconset/icon_$${s}x$${s}.png > /dev/null; \
	done
	for s in 16 32 128 256; do \
		sips -z $$((s*2)) $$((s*2)) cmd/nelko-print/icon.png --out AppIcon.iconset/icon_$${s}x$${s}@2x.png > /dev/null; \
	done
	iconutil -c icns AppIcon.iconset -o "$(MACOS_APP)/Contents/Resources/AppIcon.icns"
	rm -r AppIcon.iconset
	codesign --force --sign "$(MACOS_SIGN_IDENTITY)" "$(MACOS_APP)"

# Copy the app bundle to ~/Applications
install-macos: app-macos
	mkdir -p "$(HOME)/Applications"
	rm -rf "$(HOME)/Applications/$(MACOS_APP)"
	cp -R "$(MACOS_APP)" "$(HOME)/Applications/"

# Build for all platforms
build-all: build-linux build-windows

# === System dependency installation ===

# Install system deps (Ubuntu/Zorin). The Wayland and xkbcommon headers are
# for GLFW 3.4, which Fyne uses.
install-deps:
	sudo apt install -y libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev wayland-protocols bluez

# Install cross-compilation tools for Windows builds
install-cross-deps:
	sudo apt install -y mingw-w64

# === Bluetooth utilities ===

# List paired Bluetooth devices
list-bt:
	bluetoothctl devices Paired

# Legacy manual connection commands (no longer needed for normal usage)
# Connect to printer (usage: make connect MAC=XX:XX:XX:XX:XX:XX)
connect:
	sudo rfcomm connect /dev/rfcomm0 $(MAC) 1

# Release rfcomm device
disconnect:
	sudo rfcomm release /dev/rfcomm0
