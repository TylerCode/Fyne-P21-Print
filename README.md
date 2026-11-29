# Nelko P21 Print

A desktop label maker for the **Nelko P21** thermal label printer, for macOS,
Linux and Windows. Written in Go with [Fyne](https://fyne.io).

<img width="691" height="607" alt="Screenshot of Nelko P21 Print" src="https://github.com/user-attachments/assets/d9cfd7af-1121-44f5-845a-ff8512c2498d" />

## About this fork

This is a fork of [TylerCode/Fyne-P21-Print](https://github.com/TylerCode/Fyne-P21-Print).
Several people have forked it and each added something useful. I'm collecting
the best of those changes in one place to build the best version of the
Nelko P21 Print app so far.

Merged so far:

| From | What it adds |
|------|--------------|
| [TylerCode](https://github.com/TylerCode/Fyne-P21-Print) | The original app: image, text and Designer tabs, Linux/Windows/macOS support |
| [andrewkolos](https://github.com/andrewkolos/Fyne-P21-Print) | Each tab prints its own content, text auto-fit, actual-size preview, Cable tab, battery level in the status bar |
| [7DSMeliodas](https://github.com/7DSMeliodas/Fyne-P21-Print) | Fix for a multi-minute freeze when the printer doesn't answer a query |
| [giray](https://github.com/giray/Fyne-P21-Print) | Bluetooth LE support: connect without pairing, works with BLE-only P21 units |
| [allan-stampe](https://github.com/allan-stampe/nelko-p21-ask-edition) | Font choice: Regular, Bold or Mono |
| [7DSMeliodas](https://github.com/7DSMeliodas/Fyne-P21-Print) | Designer text alignment, label size saved in designs, typed-in position and size |
| [zhouxule](https://github.com/zhouxule/Fyne-P21-Print) | Idea: turn landscape images to fill the label |
| [xXJohnConstantinexX](https://github.com/xXJohnConstantinexX/Fyne-P21-Print) | Emoji in labels, using the Noto Emoji font |
| [cruftex's request](https://github.com/TylerCode/Fyne-P21-Print/issues/9) | Command-line printing |
| this fork | Manual font size alongside auto-fit, side padding, print history, label-icon picker, auto-reconnect over Bluetooth LE, macOS app bundle |

The printer protocol comes from the reverse engineering work in
[merlinschumacher/nelko-p21-print](https://github.com/merlinschumacher/nelko-p21-print).

I develop and test this fork on macOS only. The Linux and Windows builds
compile, but I don't run them myself, so expect rough edges there. Reports
and fixes are welcome.

## Features

- **Text labels** with automatic or manual font size, horizontal, vertical or
  auto-rotated, left/center/right alignment, Regular/Bold/Mono fonts, side
  padding and a history of printed labels; lines break at spaces, "-" and "/"
- **Emoji** in text (🏠 ⚡ 📦 …): type them or pick one from the label-icon button
- **Image labels** from PNG, JPG, GIF, BMP or WebP, with threshold and invert
- **Cable labels** that wrap around or flag off a cable; a flag turns its text
  across the tab when it fits larger there. Fit the text or pick a font size
- **Designer**: place text, images, barcodes (QR, Aztec, DataMatrix, Code128)
  and shapes freely; save/load `.nlbl` files and export PNG
- **Bluetooth LE or classic Bluetooth**, battery level, copies, print density
- Label sizes: 12x40, 14x40 (default), 14x50, 14x75 and 15x30 mm

## Download

Prebuilt builds for each version are on the
[Releases page](https://github.com/andrelung/Fyne-P21-Print/releases/latest):

| System | File |
|--------|------|
| macOS (Apple silicon) | `nelko-print-<version>-macos-arm64.zip` |
| Windows (64-bit) | `nelko-print-<version>-windows-amd64.zip` |
| Linux (x86-64) | `nelko-print-<version>-linux-amd64.tar.gz` |

The builds aren't signed by a registered developer, so your system warns
the first time you open the app (see below for each system). You can also
build the app yourself from source, as described in the sections below.

## Install on macOS

**From the download:** unzip it and move **Nelko P21 Print.app** to your
Applications folder. macOS blocks the first start because the app isn't
notarized: open it once, then go to **System Settings → Privacy & Security**
and click **Open Anyway**. Then continue with step 4 below. The download is
for Apple silicon Macs; on an Intel Mac, build it from source.

**From source** (takes a few minutes):

1. Install the tools (skip any you already have):
   ```bash
   xcode-select --install
   ```
   ```bash
   brew install go
   ```
2. Download and build the app, then copy it to `~/Applications`:
   ```bash
   git clone https://github.com/andrelung/Fyne-P21-Print.git && cd Fyne-P21-Print && make install-macos
   ```
3. Open **Nelko P21 Print** from `~/Applications` (or Spotlight).
4. Turn the printer on. In the **Bluetooth LE** row, click the search
   button, pick your printer and click **Connect**. If it's the only printer
   found, the app connects by itself. macOS asks once for Bluetooth
   permission; click **Allow**. No pairing needed.

To update later, run `git pull && make install-macos` in the same folder.
macOS asks for Bluetooth permission again after each rebuild, because each
build gets a new ad-hoc signature. To keep the permission, sign with a code
signing certificate from your keychain:
`make install-macos MACOS_SIGN_IDENTITY="Your certificate name"`.

> Always start the app as **Nelko P21 Print.app**. Bluetooth LE doesn't work
> if you run the bare `nelko-print` binary: macOS stops it on the first scan.

## Command line

Any argument starts command-line mode instead of the window, so labels can
be printed from scripts:

```bash
nelko-print --template small --text "Hello World!"   # a saved label from the Label library
nelko-print --text "Kitchen" --font Bold --copies 2
nelko-print --design shelf.nlbl                       # a Designer file
nelko-print --image logo.png --printer /dev/cu.P21    # a specific serial port
nelko-print --text "Test" --output test.png           # render only, no printer
nelko-print --list-templates
nelko-print --list-printers
```

By default it prints to the Bluetooth LE printer the app last connected to
(or the first one it finds). Run `nelko-print --help` for all options.

On macOS the binary is inside the app; link it into your `PATH` once:
`ln -s "$HOME/Applications/Nelko P21 Print.app/Contents/MacOS/nelko-print" /usr/local/bin/nelko-print`.
macOS asks once for Bluetooth access for Nelko P21 Print.

## Install on Linux

**From the download:** unpack it and run `./nelko-print`. It needs OpenGL
and BlueZ, which most desktop systems have.

**From source:**

```bash
./setup.sh      # installs dependencies and builds ./nelko-print
./nelko-print
```

Use the **Bluetooth LE** row (no pairing needed), or pair the printer
in your system settings and use the **classic Bluetooth** row below it.
The classic connection asks for your password via `pkexec`.

## Install on Windows

**From the download:** unzip it and run `nelko-print.exe`. If Windows
SmartScreen warns about an unknown app, click **More info → Run anyway**.

**From source:** build with Go 1.26+ and MinGW using
`scripts/build-windows.sh` (adds the icon and hides the console window), or
cross-compile from Linux with `make build-windows`.

Then either use the **Bluetooth LE** row, or pair the printer in Windows
Bluetooth settings and select its COM port.

## Troubleshooting

- **Printer not found:** make sure it's switched on and nearby. For the classic
  classic Bluetooth row it must also be paired in your system settings.
- **"Host is down" (Linux) or no COM port (Windows):** your printer is
  probably Bluetooth LE-only. Use the **Bluetooth LE** row.
- **"Permission denied" on `/dev/rfcomm0` (Linux):** run
  `sudo usermod -aG dialout $USER`, then log out and back in.
- **macOS app closes when you click the BLE search button:** you started the
  bare binary instead of the `.app`. Use `make install-macos` and open the app.

## How it works

The app sends TSPL2 print commands to the printer. Over classic Bluetooth they
go through a serial port (`/dev/cu.*` on macOS, `/dev/rfcommN` on Linux, a COM
port on Windows). Over Bluetooth LE they're written to GATT characteristic
`ff02` of service `ff00`, and replies arrive on `ff01`.

## License

MIT, see [LICENSE](LICENSE). The bundled Noto Emoji font is under the SIL Open
Font License, see [internal/fonts/NotoEmoji-OFL.txt](internal/fonts/NotoEmoji-OFL.txt).
