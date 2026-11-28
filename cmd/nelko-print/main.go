package main

import (
	_ "embed"
	"fmt"
	"image"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nelko-print/internal/ble"
	"nelko-print/internal/fonts"
	"nelko-print/internal/imaging"
	"nelko-print/internal/label"
	"nelko-print/internal/printer"
	"nelko-print/internal/tspl"
)

//go:embed icon.png
var appIcon []byte

const (
	AppVersion = "1.3.0"
	AppName    = "Nelko P21 Print"
)

type App struct {
	fyneApp    fyne.App
	window     fyne.Window
	printer    *printer.Printer
	rfcommConn *printer.RFCOMMConnection
	sourceImg  image.Image // what Print sends; follows the active tab
	loadedImg  image.Image // last image loaded on the Image tab
	autoRotate bool        // turn loaded images to fit the label's shape
	previewImg *canvas.Image

	// previewDots is the current preview at printer resolution (one pixel
	// per dot); previewImg shows it simulated at actual size.
	previewMu      sync.Mutex
	previewDots    image.Image
	previewPxPerMM float64
	previewScale   float32

	// activeTab is the title of the selected editing tab. The shared preview
	// and the Print button follow it, so each tab's settings are re-applied
	// when it is selected.
	activeTab string

	// Settings
	labelSize tspl.LabelSize
	density   int
	threshold uint8
	copies    int
	invert    bool

	// Widgets that need updating
	statusLabel    *widget.Label
	batteryLabel   *widget.Label
	connectBtn     *widget.Button
	printBtn       *widget.Button
	btDeviceSelect *widget.Select
	portSelect     *widget.Select
	refreshBTBtn   *widget.Button

	// Bluetooth devices cache
	btDevices []printer.BluetoothDevice

	// Bluetooth LE (BLE-only P21 units)
	bleDeviceSelect *tapSelect
	bleScanBtn      *widget.Button
	bleScanRing     *scanRing // progress ring over bleScanBtn while scanning
	bleScanning     atomic.Bool
	bleConnectBtn   *widget.Button
	bleDevices      []printer.BluetoothDevice

	// Text mode
	textEntry     *widget.Entry
	orientation   imaging.Orientation
	fontSize      float64 // points, used when fitText is off
	fitText       bool    // pick the largest size that fits the label
	textPaddingMM float64 // clear space at the label's sides, in mm
	textFont      string  // fonts.Regular/Bold/Mono

	// Remembered settings (settings.go).
	saver               settingsSaver
	savedText           string // Text tab text restored at start
	textOrientationName string // Text tab orientation dropdown value

	// Print history (history.go), set up with the Text tab widgets.
	currentTextEntry func() textHistoryEntry
	applyTextEntry   func(textHistoryEntry)
	textInvert       bool
	wordBreakOnly    bool

	// Cable mode
	cable cableTab

	// Designer mode
	designDoc  *label.Document
	sizeSelect *widget.Select // label size; set when loading a design

	tabs         *container.AppTabs
	tabItems     map[string]*container.TabItem // by title, for opening saved labels
	designCanvas *labelCanvas
	designProps  *fyne.Container

	// Connection health monitor
	healthStop chan struct{}
}

func main() {
	useNotoEmojiInUI() // before any widget draws text
	// A fixed ID (same as the macOS bundle ID) gives the app persistent
	// preferences, used to remember the last BLE printer.
	a := app.NewWithID("io.github.fyne-p21-print")
	a.SetIcon(fyne.NewStaticResource("icon.png", appIcon))
	w := a.NewWindow(fmt.Sprintf("%s v%s", AppName, AppVersion))
	w.Resize(fyne.NewSize(720, 660))

	nelkoApp := &App{
		fyneApp:             a,
		window:              w,
		labelSize:           tspl.Label14x40,
		density:             defaultDensity,
		threshold:           128,
		copies:              1,
		invert:              false,
		orientation:         imaging.Vertical, // "Horizontal" in the UI, see textOrientation
		fontSize:            24,
		textFont:            fonts.Regular,
		textOrientationName: "Horizontal",
		fitText:             true,
		textInvert:          false,
		wordBreakOnly:       true,
		designDoc:           &label.Document{},
		activeTab:           "Designer", // default tab, as in the official app
		autoRotate:          true,
	}

	// Set up menu
	nelkoApp.loadSettings() // before buildUI, so widgets start with them
	w.SetMainMenu(nelkoApp.buildMenu())
	w.SetContent(nelkoApp.buildUI())
	nelkoApp.saver.ready = true // widget setup is done; save changes from now on
	a.Lifecycle().SetOnStopped(nelkoApp.saveSettings)
	w.SetOnClosed(func() {
		nelkoApp.cleanup()
	})
	w.ShowAndRun()
}

func (a *App) buildMenu() *fyne.MainMenu {
	// Help menu with About
	aboutItem := fyne.NewMenuItem("About", func() {
		a.showAboutDialog()
	})

	helpMenu := fyne.NewMenu("Help", aboutItem)

	return fyne.NewMainMenu(a.buildEditMenu(), helpMenu)
}

func (a *App) showAboutDialog() {
	content := container.NewVBox(
		widget.NewLabelWithStyle(AppName, fyne.TextAlignCenter, fyne.TextStyle{Bold: true}),
		widget.NewLabel(fmt.Sprintf("Version %s", AppVersion)),
		widget.NewSeparator(),
		widget.NewLabel("A label printing app for the Nelko P21 thermal printer."),
		widget.NewLabel(""),
		widget.NewLabel("Based on reverse engineering work from:"),
		widget.NewHyperlink("merlinschumacher/nelko-p21-print", parseURL("https://github.com/merlinschumacher/nelko-p21-print")),
		widget.NewLabel(""),
		widget.NewLabel("Built with Fyne and Go"),
	)

	dialog.ShowCustom("About", "Close", content, a.window)
}

// Text tab side padding, remembered between launches.
const (
	prefTextPadding      = "textPaddingMM"
	defaultTextPaddingMM = 1.0
)

// defaultDensity is the print density the app starts with (TSPL DENSITY 0-15).
const defaultDensity = 10

// setupHowToURL is the pairing/connection how-to in the original project.
const setupHowToURL = "https://github.com/TylerCode/Fyne-P21-Print#usage"

func parseURL(urlStr string) *url.URL {
	u, _ := url.Parse(urlStr)
	return u
}

func (a *App) cleanup() {
	if a.printer != nil {
		a.printer.Close()
	}
	if a.rfcommConn != nil {
		a.rfcommConn.Close()
	}
}

func (a *App) buildUI() fyne.CanvasObject {
	// Status bar
	a.statusLabel = widget.NewLabel("Not connected")
	a.batteryLabel = widget.NewLabel("")

	// === PRINTER SECTION ===
	// One header for both connection rows; (i) at its right edge opens the
	// original project's how-to for pairing and connecting.
	btHelpBtn := widget.NewButtonWithIcon("", theme.InfoIcon(), func() {
		_ = a.fyneApp.OpenURL(parseURL(setupHowToURL))
	})
	btHelpBtn.Importance = widget.LowImportance
	printerHeader := container.NewBorder(nil, nil, sectionHeading("Printer"), btHelpBtn)

	// Classic (paired) Bluetooth row; the placeholder names the connection.
	a.btDeviceSelect = widget.NewSelect([]string{}, func(s string) {})
	a.btDeviceSelect.PlaceHolder = "Printers paired over classic Bluetooth"
	a.refreshBTBtn = widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		a.refreshBluetoothDevices()
	})

	a.connectBtn = widget.NewButton("Connect", func() {
		a.connectBluetooth()
	})

	// Refresh BT devices on startup
	go a.refreshBluetoothDevices()

	btRow := container.NewBorder(
		nil, nil, nil,
		container.NewHBox(a.refreshBTBtn, a.connectBtn),
		a.btDeviceSelect,
	)

	// Bluetooth LE row (no pairing needed), shown first.
	// Tapping the dropdown while it has no printers starts a scan.
	a.bleDeviceSelect = newTapSelect(func() {
		if len(a.bleDevices) == 0 {
			go a.scanBLEDevices(false)
		}
	})
	a.bleDeviceSelect.PlaceHolder = "Bluetooth LE (no pairing)"
	a.bleScanBtn = widget.NewButtonWithIcon("", theme.SearchIcon(), func() {
		go a.scanBLEDevices(false)
	})
	a.bleScanRing = newScanRing()
	a.bleConnectBtn = widget.NewButton("Connect", func() {
		a.connectBLE()
	})

	bleRow := container.NewBorder(
		nil, nil, nil,
		container.NewHBox(container.NewStack(a.bleScanBtn, a.bleScanRing.raster), a.bleConnectBtn),
		a.bleDeviceSelect,
	)

	// Scan on start and reconnect to the remembered printer if it is found.
	// Wait until the app's event loop runs: on macOS, CoreBluetooth reports
	// its power state through the main queue, and enabling it earlier times
	// out (after which the BLE library refuses to retry).
	a.fyneApp.Lifecycle().SetOnStarted(func() {
		go a.scanBLEDevices(true)
	})

	// === MANUAL PORT SECTION (collapsible/advanced) ===
	a.portSelect = widget.NewSelect([]string{}, func(s string) {})
	a.refreshPorts()

	manualConnectBtn := widget.NewButton("Connect Port", func() {
		a.connectManualPort()
	})

	manualRefreshBtn := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		a.refreshPorts()
	})

	manualRow := container.NewBorder(
		nil, nil, nil,
		container.NewHBox(manualRefreshBtn, manualConnectBtn),
		a.portSelect,
	)

	// Advanced section (manual port)
	advancedContent := container.NewVBox(
		widget.NewLabel("For a port connected outside the app, e.g. /dev/rfcomm0:"),
		manualRow,
	)

	// Print settings
	sizeOptions := make([]string, len(tspl.AllSizes))
	for i, s := range tspl.AllSizes {
		sizeOptions[i] = s.Name
	}
	sizeSelect := widget.NewSelect(sizeOptions, func(s string) {
		for _, size := range tspl.AllSizes {
			if size.Name == s {
				a.labelSize = size
				a.settingsChanged()
				if a.designCanvas != nil {
					a.designCanvas.SetSize(size)
				}
				a.refreshActivePreview()
				break
			}
		}
	})
	sizeSelect.SetSelected(a.labelSize.Name)
	a.sizeSelect = sizeSelect

	// Density is the printer's TSPL DENSITY setting (0-15): how much heat the
	// print head uses, i.e. how dark the print comes out. The value sits at
	// the right of the header; the slider ends are marked Lighter/Darker.
	densityValue := widget.NewLabel(fmt.Sprint(a.density))
	densityHeader := container.NewBorder(nil, nil,
		widget.NewLabel(fmt.Sprintf("Print Density (Default: %d)", defaultDensity)), densityValue)
	densitySlider := widget.NewSlider(0, 15)
	densitySlider.Value = float64(a.density)
	densitySlider.OnChanged = func(f float64) {
		a.density = int(f)
		a.settingsChanged()
		densityValue.SetText(fmt.Sprint(a.density))
	}
	densityScale := container.NewGridWithColumns(2,
		caption("Lighter", fyne.TextAlignLeading),
		caption("Darker", fyne.TextAlignTrailing))

	copiesEntry := widget.NewEntry()
	copiesEntry.SetText(fmt.Sprint(a.copies))
	copiesEntry.OnChanged = func(s string) {
		var n int
		fmt.Sscanf(s, "%d", &n)
		if n > 0 {
			a.copies = n
			a.settingsChanged()
		}
	}

	// Print button
	a.printBtn = widget.NewButton("Print", func() {
		a.print()
	})
	a.printBtn.Importance = widget.HighImportance
	a.printBtn.Disable()

	// === IMAGE TAB ===
	thresholdSlider := widget.NewSlider(0, 255)
	thresholdSlider.Value = float64(a.threshold)
	thresholdSlider.OnChanged = func(f float64) {
		a.threshold = uint8(f)
		a.settingsChanged()
		a.updatePreview()
	}

	autoRotateCheck := widget.NewCheck("Auto-rotate to fit label", func(b bool) {
		a.autoRotate = b
		a.settingsChanged()
		a.refreshActivePreview()
	})
	autoRotateCheck.SetChecked(a.autoRotate)

	invertCheck := widget.NewCheck("Invert", func(b bool) {
		a.invert = b
		a.settingsChanged()
		a.updatePreview()
	})
	invertCheck.SetChecked(a.invert)

	loadBtn := widget.NewButton("Load Image", func() {
		a.loadImage()
	})

	imageSettings := widget.NewForm(
		widget.NewFormItem("Threshold", thresholdSlider),
		widget.NewFormItem("", invertCheck),
		widget.NewFormItem("", autoRotateCheck),
	)

	imageTab := container.NewVBox(
		loadBtn,
		imageSettings,
	)

	// === TEXT TAB ===
	a.textEntry = widget.NewMultiLineEntry()
	a.textEntry.SetPlaceHolder("Enter label text...")
	a.textEntry.SetMinRowsVisible(3)
	a.textEntry.OnChanged = func(s string) {
		a.updateTextPreview()
		a.settingsChanged()
	}
	a.textEntry.SetText(a.savedText) // remembered from the last session

	orientationSelect := widget.NewSelect([]string{"Horizontal", "Vertical"}, func(s string) {
		a.orientation = textOrientation(s)
		a.textOrientationName = s
		a.settingsChanged()
		a.updateTextPreview()
	})
	orientationSelect.SetSelected(a.textOrientationName)

	// Font (from allan-stampe's fork). Bold reads best on thermal labels.
	fontSelect := widget.NewSelect(fonts.Names, func(s string) {
		a.textFont = s
		a.settingsChanged()
		a.updateTextPreview()
	})
	fontSelect.SetSelected(a.textFont)

	textInvertCheck := widget.NewCheck("Invert", func(b bool) {
		a.textInvert = b
		a.settingsChanged()
		a.updateTextPreview()
	})
	textInvertCheck.SetChecked(a.textInvert)

	wordBreakCheck := widget.NewCheck("Break on space only", func(b bool) {
		a.wordBreakOnly = b
		a.settingsChanged()
		a.updateTextPreview()
	})
	wordBreakCheck.SetChecked(a.wordBreakOnly)

	// When checked, the slider is ignored and the largest size that fits
	// the label is used instead.
	fitTextCheck := widget.NewCheck("Fit text size to label", func(b bool) {
		a.fitText = b
		a.settingsChanged()
		a.updateTextPreview()
	})
	fitTextCheck.SetChecked(a.fitText)

	// Side padding keeps the text clear of the label's ends (in reading
	// direction). Remembered between launches.
	a.textPaddingMM = a.fyneApp.Preferences().FloatWithFallback(prefTextPadding, defaultTextPaddingMM)
	paddingLabel := widget.NewLabel("")
	setPaddingLabel := func() {
		paddingLabel.SetText(fmt.Sprintf("%.1f mm", a.textPaddingMM))
	}
	setPaddingLabel()
	paddingSlider := widget.NewSlider(0, 5)
	paddingSlider.Step = 0.5
	paddingSlider.Value = a.textPaddingMM
	paddingSlider.OnChanged = func(v float64) {
		a.textPaddingMM = v
		a.fyneApp.Preferences().SetFloat(prefTextPadding, v)
		setPaddingLabel()
		a.updateTextPreview()
	}

	// Fyne 2.4 sliders cannot be disabled, so moving the slider is taken as
	// choosing a manual size and unticks "fit".
	fontSizeSlider := widget.NewSlider(4, 72)
	fontSizeSlider.Value = a.fontSize
	fontSizeSlider.OnChanged = func(f float64) {
		a.fontSize = f
		a.settingsChanged()
		if a.fitText {
			fitTextCheck.SetChecked(false) // re-renders via its callback
			return
		}
		a.updateTextPreview()
	}

	textSettings := widget.NewForm(
		widget.NewFormItem("Orientation", orientationSelect),
		widget.NewFormItem("Font", fontSelect),
		widget.NewFormItem("Font Size", fontSizeSlider),
		widget.NewFormItem("", fitTextCheck),
		widget.NewFormItem("Side padding", container.NewBorder(nil, nil, nil, paddingLabel, paddingSlider)),
		widget.NewFormItem("", textInvertCheck),
		widget.NewFormItem("", wordBreakCheck),
	)

	// Snapshot of the Text tab, recorded in the history when it prints.
	a.currentTextEntry = func() textHistoryEntry {
		return textHistoryEntry{
			Text:          a.textEntry.Text,
			LabelSize:     a.labelSize.Name,
			Orientation:   orientationSelect.Selected,
			FontName:      a.textFont,
			FitText:       a.fitText,
			FontSize:      a.fontSize,
			Invert:        a.textInvert,
			WordBreakOnly: a.wordBreakOnly,
			PaddingMM:     a.textPaddingMM,
		}
	}
	// Restore a history entry through the widgets, so their callbacks keep
	// the app state and preview in sync.
	a.applyTextEntry = func(e textHistoryEntry) {
		sizeSelect.SetSelected(e.LabelSize)
		orientationSelect.SetSelected(e.Orientation)
		if e.FontName == "" {
			e.FontName = fonts.Regular // entries saved before fonts existed
		}
		fontSelect.SetSelected(e.FontName)
		fontSizeSlider.SetValue(e.FontSize) // unticks "fit"; set it after
		fitTextCheck.SetChecked(e.FitText)
		paddingSlider.SetValue(e.PaddingMM)
		textInvertCheck.SetChecked(e.Invert)
		wordBreakCheck.SetChecked(e.WordBreakOnly)
		a.textEntry.SetText(e.Text)
	}
	historyBtn := widget.NewButtonWithIcon("History…", theme.HistoryIcon(), func() {
		a.showTextHistory()
	})

	textTab := container.NewVBox(
		// Label-icon picker next to the text (emoji render in the preview
		// and print; Fyne's text field itself may show them as boxes).
		container.NewBorder(nil, nil, nil, a.emojiPickerButton(a.textEntry), a.textEntry),
		textSettings,
		container.NewHBox(historyBtn),
	)

	// === TABS ===
	designerTab := container.NewTabItem("Designer", a.buildDesignerTab())
	tabs := container.NewAppTabs(
		designerTab, // leftmost and selected at start, like the official app
		container.NewTabItem("Image", imageTab),
		container.NewTabItem("Text", textTab),
		container.NewTabItem("Cable", a.buildCableTab()),
	)
	a.tabs = tabs
	a.tabItems = map[string]*container.TabItem{}
	for _, ti := range tabs.Items {
		a.tabItems[ti.Text] = ti
	}
	tabs.OnSelected = func(ti *container.TabItem) {
		a.activeTab = ti.Text
		a.refreshActivePreview()
	}

	// Preview
	a.previewImg = canvas.NewImageFromImage(nil)
	a.previewImg.SetMinSize(fyne.NewSize(150, 60))
	a.previewImg.FillMode = canvas.ImageFillContain
	go a.watchPreviewScreen()

	// Open on the Designer, like the official Nelko app. Selected here,
	// once the preview it renders into exists.
	tabs.Select(designerTab)

	// Left panel - Connection and Settings
	leftPanel := container.NewVBox(
		// Printer section: both connection rows, then the manual port as
		// a collapsed part of the same section.
		printerHeader,
		bleRow,
		btRow,
		disclosure("Manual serial port", advancedContent),
		widget.NewSeparator(),
		// Label section: settings for what is printed.
		sectionHeading("Label"),
		widget.NewLabel("Size"),
		sizeSelect,
		densityHeader,
		densitySlider,
		densityScale,
		widget.NewLabel("Copies"),
		copiesEntry,
		widget.NewButtonWithIcon("Label library…", theme.StorageIcon(), a.showLibrary),
		widget.NewSeparator(),
		a.printBtn,
	)

	// Right panel: draggable split between the editing tabs (top) and the
	// shared mono preview (bottom). Default gives the tabs/canvas most of the
	// height; drag the divider to resize either side.
	rightPanel := container.NewVSplit(tabs, container.NewCenter(a.previewImg))
	rightPanel.SetOffset(0.66)

	content := container.NewHSplit(leftPanel, rightPanel)
	content.SetOffset(0.38)

	return container.NewBorder(
		nil,
		container.NewBorder(nil, nil, nil, a.batteryLabel, a.statusLabel),
		nil, nil,
		content,
	)
}

func (a *App) refreshBluetoothDevices() {
	a.statusLabel.SetText("Scanning for paired devices...")

	devices, err := printer.ListPairedBluetoothDevices()
	if err != nil {
		a.statusLabel.SetText(fmt.Sprintf("BT scan failed: %v", err))
		return
	}

	a.btDevices = devices

	// Build display list
	options := make([]string, len(devices))
	for i, d := range devices {
		options[i] = fmt.Sprintf("%s (%s)", d.Name, d.MAC)
	}

	// Keep the user's choice if it is still listed; otherwise auto-select
	// only a device that looks like the printer. Other ports (e.g. USB
	// modems on macOS) stay unselected, so the row shows its placeholder.
	prev := a.btDeviceSelect.Selected
	a.btDeviceSelect.Options = options
	a.btDeviceSelect.ClearSelected()
	selectedIdx := -1
	for i, d := range devices {
		if options[i] == prev {
			selectedIdx = i
			break
		}
		name := strings.ToLower(d.Name)
		if selectedIdx < 0 && (strings.Contains(name, "nelko") || strings.Contains(name, "p21")) {
			selectedIdx = i
		}
	}
	if selectedIdx >= 0 {
		a.btDeviceSelect.SetSelected(options[selectedIdx])
	}
	a.btDeviceSelect.Refresh()

	a.statusLabel.SetText(fmt.Sprintf("Found %d paired device(s)", len(devices)))
}

func (a *App) refreshPorts() {
	// Look for /dev/rfcomm* devices (Linux)
	ports, _ := printer.FindRFCOMMDevices()

	// Add platform-detected serial ports (COM* on Windows, /dev/cu.* on macOS, etc.)
	if platPorts, err := printer.ListSerialPorts(); err == nil {
		for _, p := range platPorts {
			found := false
			for _, existing := range ports {
				if existing == p {
					found = true
					break
				}
			}
			if !found {
				ports = append(ports, p)
			}
		}
	}

	// Also add common serial ports
	commonPorts := []string{"/dev/rfcomm0", "/dev/rfcomm1", "/dev/ttyUSB0", "/dev/ttyACM0"}
	for _, p := range commonPorts {
		if _, err := os.Stat(p); err == nil {
			found := false
			for _, existing := range ports {
				if existing == p {
					found = true
					break
				}
			}
			if !found {
				ports = append(ports, p)
			}
		}
	}

	a.portSelect.Options = ports
	if len(ports) > 0 {
		a.portSelect.SetSelected(ports[0])
	}
}

func (a *App) getSelectedBluetoothDevice() *printer.BluetoothDevice {
	selectedIdx := a.btDeviceSelect.SelectedIndex()
	if selectedIdx < 0 || selectedIdx >= len(a.btDevices) {
		return nil
	}
	return &a.btDevices[selectedIdx]
}

func (a *App) connectBluetooth() {
	// If already connected, disconnect
	if a.printer != nil {
		a.disconnect()
		return
	}

	device := a.getSelectedBluetoothDevice()
	if device == nil {
		dialog.ShowError(fmt.Errorf("no Bluetooth device selected"), a.window)
		return
	}

	// Check for rfcomm
	if err := printer.CheckRFCOMMInstalled(); err != nil {
		dialog.ShowError(err, a.window)
		return
	}

	// Check for privilege helper
	helper := printer.CheckPrivilegeHelper()
	if helper == "" {
		dialog.ShowError(fmt.Errorf("no privilege helper found (need pkexec or sudo)"), a.window)
		return
	}

	// Disable button during connection
	a.connectBtn.Disable()
	a.btDeviceSelect.Disable()
	a.refreshBTBtn.Disable()

	go func() {
		a.statusLabel.SetText(fmt.Sprintf("Connecting to %s...", device.Name))

		// Establish RFCOMM connection
		conn, err := printer.EstablishRFCOMM(device.MAC, 1, func(status string) {
			a.statusLabel.SetText(status)
		})

		if err != nil {
			a.statusLabel.SetText(fmt.Sprintf("Connection failed: %v", err))
			a.connectBtn.Enable()
			a.btDeviceSelect.Enable()
			a.refreshBTBtn.Enable()

			// Show error dialog
			dialog.ShowError(fmt.Errorf("failed to connect: %v", err), a.window)
			return
		}

		a.rfcommConn = conn

		// Now connect to the serial port
		p, err := printer.Connect(conn.DevicePath)
		if err != nil {
			conn.Close()
			a.rfcommConn = nil
			a.statusLabel.SetText(fmt.Sprintf("Serial connect failed: %v", err))
			a.connectBtn.Enable()
			a.btDeviceSelect.Enable()
			a.refreshBTBtn.Enable()
			dialog.ShowError(err, a.window)
			return
		}

		a.printer = p
		a.fyneApp.Preferences().RemoveValue(prefLastBLE) // not a BLE connection
		a.connectBtn.SetText("Disconnect")
		a.connectBtn.Enable()
		a.statusLabel.SetText(fmt.Sprintf("Connected to %s via %s", device.Name, conn.DevicePath))

		// Connected: allow printing. print() guards against an empty design.
		a.printBtn.Enable()
		a.startHealthMonitor()

		// Refresh ports list to show the new device
		a.refreshPorts()
	}()
}

// prefLastBLE stores the address of the BLE printer the app was last
// connected to. It is cleared when the user disconnects or connects another
// way, so the app only reconnects on start if it was still connected when
// it was closed.
const prefLastBLE = "lastBLEAddress"

// scanBLEDevices scans for BLE printers and fills the dropdown, preselecting
// the remembered printer. With autoConnect (used on app start) it also
// reconnects to that printer if it was found and nothing is connected yet.
func (a *App) scanBLEDevices(autoConnect bool) {
	// One scan at a time: the button, the dropdown and app start can all
	// ask for one.
	if !a.bleScanning.CompareAndSwap(false, true) {
		return
	}
	defer a.bleScanning.Store(false)

	// On macOS, wait until the Bluetooth permission prompt is answered:
	// scanning earlier times out and the BLE library can't retry.
	if err := ble.WaitForBLEPermission(func() {
		a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: waiting for permission…"
		a.bleDeviceSelect.Refresh()
		a.statusLabel.SetText("Allow Bluetooth access in the macOS prompt to find printers")
	}); err != nil {
		a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: access not allowed, tap to fix"
		a.bleDeviceSelect.Refresh()
		a.statusLabel.SetText(err.Error())
		if !autoConnect { // a scan the user asked for: offer to ask again
			a.showBLEDeniedDialog()
		}
		return
	}

	done := a.showScanProgress()
	a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: scanning…"
	a.bleDeviceSelect.Refresh()
	a.statusLabel.SetText("Scanning for Bluetooth LE printers...")

	devices, err := ble.ScanBLEDevices(bleScanDuration)
	done()
	if err != nil {
		a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: scan failed, tap to retry"
		a.bleDeviceSelect.Refresh()
		a.statusLabel.SetText(fmt.Sprintf("BLE scan failed: %v", err))
		return
	}
	a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: no printer found, tap to scan"

	a.bleDevices = devices
	options := make([]string, len(devices))
	last := a.fyneApp.Preferences().String(prefLastBLE)
	selected := -1
	for i, d := range devices {
		options[i] = fmt.Sprintf("%s (%s)", d.Name, d.MAC)
		if last != "" && d.MAC == last {
			selected = i
		}
	}
	a.bleDeviceSelect.Options = options
	a.bleDeviceSelect.ClearSelected()
	if selected >= 0 {
		a.bleDeviceSelect.SetSelected(options[selected])
	} else if len(options) > 0 {
		a.bleDeviceSelect.SetSelected(options[0])
	}
	a.bleDeviceSelect.Refresh()

	a.statusLabel.SetText(fmt.Sprintf("Found %d Bluetooth LE printer(s)", len(devices)))

	if autoConnect && selected >= 0 && a.printer == nil {
		a.connectBLEDevice(devices[selected], false)
	}
}

// showBLEDeniedDialog explains that Bluetooth access was declined and
// offers to show the macOS prompt again (it never reappears by itself).
func (a *App) showBLEDeniedDialog() {
	msg := widget.NewLabel("Bluetooth access for this app was declined, so it can't search for printers over Bluetooth LE. Ask again to show the macOS prompt once more.")
	msg.Wrapping = fyne.TextWrapWord
	content := container.NewVBox(msg)
	if ble.BLEPrivacySettingsURL != "" {
		content.Add(widget.NewHyperlink("Open Bluetooth privacy settings", parseURL(ble.BLEPrivacySettingsURL)))
	}
	d := dialog.NewCustomConfirm("Bluetooth access declined", "Ask again", "Cancel", content, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			if err := ble.AskBLEPermissionAgain(); err != nil {
				dialog.ShowError(err, a.window)
				return
			}
			a.scanBLEDevices(false) // waits for the answer, then scans
		}()
	}, a.window)
	d.Resize(fyne.NewSize(420, 0))
	d.Show()
}

func (a *App) connectBLE() {
	// If already connected, disconnect
	if a.printer != nil {
		a.disconnect()
		return
	}

	idx := a.bleDeviceSelect.SelectedIndex()
	if idx < 0 || idx >= len(a.bleDevices) {
		dialog.ShowError(fmt.Errorf("no Bluetooth LE printer selected - click scan first"), a.window)
		return
	}
	go a.connectBLEDevice(a.bleDevices[idx], true)
}

// connectBLEDevice connects to a BLE printer and remembers it for the next
// app start. It blocks, so call it off the UI thread. showErrors=false is
// for the automatic reconnect on start, which only reports in the status bar.
func (a *App) connectBLEDevice(device printer.BluetoothDevice, showErrors bool) {
	a.bleConnectBtn.Disable()
	a.bleScanBtn.Disable()
	a.bleDeviceSelect.Disable()
	a.statusLabel.SetText(fmt.Sprintf("Connecting to %s over Bluetooth LE...", device.Name))

	p, err := ble.ConnectBLE(device.MAC, 20*time.Second)
	if err != nil {
		a.statusLabel.SetText(fmt.Sprintf("Connection failed: %v", err))
		a.bleConnectBtn.Enable()
		a.bleScanBtn.Enable()
		a.bleDeviceSelect.Enable()
		if showErrors {
			dialog.ShowError(err, a.window)
		}
		return
	}

	a.printer = p
	a.fyneApp.Preferences().SetString(prefLastBLE, device.MAC)
	a.bleConnectBtn.SetText("Disconnect")
	a.bleConnectBtn.Enable()
	a.statusLabel.SetText(fmt.Sprintf("Connected to %s (Bluetooth LE)", device.Name))

	// Battery is shown in the status bar by the health monitor.
	// Connected: allow printing. print() guards against an empty design.
	a.printBtn.Enable()
	a.startHealthMonitor()
}

func (a *App) connectManualPort() {
	// If already connected, disconnect
	if a.printer != nil {
		a.disconnect()
		return
	}

	port := a.portSelect.Selected
	if port == "" {
		dialog.ShowError(fmt.Errorf("no port selected"), a.window)
		return
	}

	p, err := printer.Connect(port)
	if err != nil {
		dialog.ShowError(err, a.window)
		return
	}

	a.printer = p
	a.fyneApp.Preferences().RemoveValue(prefLastBLE) // not a BLE connection
	a.connectBtn.SetText("Disconnect")
	a.statusLabel.SetText(fmt.Sprintf("Connected to %s", port))

	// Connected: allow printing. print() guards against an empty design.
	a.printBtn.Enable()
	a.startHealthMonitor()
}

// startHealthMonitor polls the printer in the background and reflects its
// liveness in the status label. It stops when stopHealthMonitor is called.
func (a *App) startHealthMonitor() {
	a.stopHealthMonitor()
	stop := make(chan struct{})
	a.healthStop = stop
	go func() {
		// Battery right away, then every minute. The query doubles as the
		// liveness check: Alive() cannot tell on Windows, where COM ports
		// stay open after the printer powers off.
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		misses := 0
		for {
			p := a.printer
			if p == nil {
				return
			}
			if !p.Alive() {
				a.statusLabel.SetText("⚠ Printer disconnected (Bluetooth link lost / powered off)")
			}
			if b, err := p.GetBattery(); err == nil {
				misses = 0
				a.showBattery(b)
			} else if misses++; misses >= 2 {
				a.batteryLabel.SetText("Battery: no reply")
			}
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	}()
}

func (a *App) showBattery(b printer.Battery) {
	switch {
	case b.Charging:
		a.batteryLabel.SetText(fmt.Sprintf("Battery %d%% (charging)", b.Level))
	case b.Level >= 99:
		// Also what it reports on USB power without the charging flag.
		a.batteryLabel.SetText("Battery 99%+")
	default:
		a.batteryLabel.SetText(fmt.Sprintf("Battery %d%%", b.Level))
	}
	if b.Level <= 15 && !b.Charging {
		a.batteryLabel.Importance = widget.DangerImportance
	} else {
		a.batteryLabel.Importance = widget.MediumImportance
	}
	a.batteryLabel.Refresh()
}

func (a *App) stopHealthMonitor() {
	if a.healthStop != nil {
		close(a.healthStop)
		a.healthStop = nil
	}
}

func (a *App) disconnect() {
	a.stopHealthMonitor()
	// Only called when the user presses Disconnect: do not reconnect on
	// the next start.
	a.fyneApp.Preferences().RemoveValue(prefLastBLE)
	// Capture and clear references first so the UI updates immediately.
	p := a.printer
	conn := a.rfcommConn
	a.printer = nil
	a.rfcommConn = nil

	// Closing the serial port can block in the OS driver (notably on macOS
	// when the Bluetooth link is already gone). Do it off the UI thread so
	// the app does not freeze.
	if p != nil || conn != nil {
		go func() {
			if p != nil {
				p.Close()
			}
			if conn != nil {
				conn.Close()
			}
		}()
	}

	a.connectBtn.SetText("Connect")
	a.btDeviceSelect.Enable()
	a.refreshBTBtn.Enable()
	a.bleConnectBtn.SetText("Connect")
	a.bleConnectBtn.Enable()
	a.bleScanBtn.Enable()
	a.bleDeviceSelect.Enable()
	a.statusLabel.SetText("Disconnected")
	a.batteryLabel.SetText("")
	a.printBtn.Disable()
}

func (a *App) loadImage() {
	a.openFile("Load image", imageExts, func(r io.Reader) error {
		img, _, err := image.Decode(r)
		if err != nil {
			return err
		}
		a.loadedImg = img
		a.sourceImg = a.imageTabSource()
		a.updatePreview()
		if a.printer != nil {
			a.printBtn.Enable()
		}
		return nil
	})
}

// imageTabSource is the loaded image as the Image tab prints it: turned a
// quarter turn when that lets it fill the label (idea from zhouxule's fork).
func (a *App) imageTabSource() image.Image {
	if a.loadedImg == nil || !a.autoRotate {
		return a.loadedImg
	}
	return imaging.RotateToFit(a.loadedImg, a.labelSize.PixelW, a.labelSize.PixelH)
}

// refreshActivePreview re-renders the shared preview (and a.sourceImg, which
// Print uses) from the selected tab's own content and settings.
func (a *App) refreshActivePreview() {
	switch a.activeTab {
	case "Text":
		a.updateTextPreview()
	case "Cable":
		a.updateCablePreview()
	case "Designer":
		a.renderDesignPreview()
	default:
		a.sourceImg = a.imageTabSource()
		if a.sourceImg == nil {
			a.clearPreview()
			return
		}
		a.updatePreview()
	}
}

func (a *App) clearPreview() {
	// sizeSelect.SetSelected fires before the preview widget exists.
	if a.previewImg == nil {
		return
	}
	a.showPreview(nil)
}

func (a *App) updatePreview() {
	if a.sourceImg == nil {
		return
	}

	// Convert to monochrome for preview
	mono := imaging.ToMonochrome(a.sourceImg, a.labelSize.PixelW, a.labelSize.PixelH, a.threshold, a.invert)
	preview := imaging.PreviewMonochrome(mono, a.labelSize.PixelW, a.labelSize.PixelH)

	// Show text labels landscape, the way they are read and the way the
	// Designer shows them. Loaded images are previewed as they print.
	if a.activeTab == "Text" || a.activeTab == "Cable" {
		preview = imaging.RotatePreviewForDisplay(preview)
	}

	a.showPreview(preview)
}

// showPreview displays dots (one pixel per printer dot, or nil to clear) as
// a simulated print at actual size on the current monitor.
func (a *App) showPreview(dots image.Image) {
	a.previewMu.Lock()
	defer a.previewMu.Unlock()
	a.previewDots = dots
	// Widgets fire callbacks while buildUI is still running (e.g. the label
	// size dropdown); the preview widget may not exist yet. The tab is
	// rendered again once it is selected.
	if a.previewImg == nil {
		return
	}
	a.renderPreviewLocked()
}

func (a *App) renderPreviewLocked() {
	scale := a.window.Canvas().Scale()
	pxPerMM := screenPxPerMM()
	if pxPerMM <= 0 {
		pxPerMM = float64(scale) * 96 / 25.4 // Windows' nominal DPI
	}
	a.previewPxPerMM, a.previewScale = pxPerMM, scale

	if a.previewDots == nil {
		a.previewImg.Image = nil
		a.previewImg.SetMinSize(fyne.NewSize(150, 60))
		a.previewImg.Refresh()
		return
	}
	// The label is as long as the print area in whichever direction it runs.
	wMM, hMM := a.labelSize.Width, a.labelSize.Height
	if b := a.previewDots.Bounds(); b.Dx() > b.Dy() {
		wMM, hMM = hMM, wMM
	}
	img := imaging.SimulatePrint(a.previewDots, wMM, hMM, pxPerMM)
	// Fyne draws one unit as Scale() physical pixels, so this is 1:1.
	b := img.Bounds()
	a.previewImg.Image = img
	a.previewImg.SetMinSize(fyne.NewSize(float32(b.Dx())/scale, float32(b.Dy())/scale))
	a.previewImg.Refresh()
}

// watchPreviewScreen re-renders the preview when the window moves to a
// monitor with a different pixel density or scale, keeping it actual size.
func (a *App) watchPreviewScreen() {
	for range time.Tick(time.Second) {
		pxPerMM, scale := screenPxPerMM(), a.window.Canvas().Scale()
		a.previewMu.Lock()
		if (pxPerMM > 0 && pxPerMM != a.previewPxPerMM) || scale != a.previewScale {
			a.renderPreviewLocked()
		}
		a.previewMu.Unlock()
	}
}

// textOrientation maps the Text tab's dropdown to an imaging.Orientation.
// The dropdown names orientation as the label is read (landscape, like the
// Designer canvas): "Horizontal" runs the text along the label's length.
// imaging.Orientation is relative to the print head, which spans the label's
// short side, so the two names are swapped.
func textOrientation(s string) imaging.Orientation {
	if s == "Vertical" {
		return imaging.Horizontal
	}
	return imaging.Vertical
}

func (a *App) updateTextPreview() {
	// Text tab widgets fire their callbacks while the UI is still being built
	// (e.g. orientationSelect.SetSelected); only render when the tab is shown.
	if a.activeTab != "Text" {
		return
	}
	text := a.textEntry.Text
	if text == "" {
		a.sourceImg = nil
		a.clearPreview()
		return
	}

	fontSize := a.fontSize
	if a.fitText {
		fontSize = 0 // <= 0 makes the renderer auto-fit
	}
	opts := imaging.TextOptions{
		FontName:      a.textFont,
		FontSize:      fontSize,
		Orientation:   a.orientation,
		Invert:        a.textInvert,
		WordBreakOnly: a.wordBreakOnly,
		PaddingX:      int(a.textPaddingMM*imaging.DotsPerMM + 0.5),
	}

	img, err := imaging.RenderTextWithOptions(text, a.labelSize.PixelW, a.labelSize.PixelH, opts)
	if err != nil {
		return
	}

	a.sourceImg = img
	a.updatePreview()

	if a.printer != nil {
		a.printBtn.Enable()
	}
}

func (a *App) print() {
	if a.printer == nil {
		dialog.ShowError(fmt.Errorf("not connected to printer"), a.window)
		return
	}

	if a.sourceImg == nil {
		dialog.ShowError(fmt.Errorf("no image loaded"), a.window)
		return
	}

	// Convert image to bitmap
	bitmap := imaging.ToMonochrome(a.sourceImg, a.labelSize.PixelW, a.labelSize.PixelH, a.threshold, !a.invert)

	// Build print job
	job := tspl.BuildPrintJob(a.labelSize, a.density, bitmap, a.copies)

	// Text tab prints go into the history once they succeed.
	var historyEntry *textHistoryEntry
	if a.activeTab == "Text" && a.currentTextEntry != nil {
		e := a.currentTextEntry()
		historyEntry = &e
	}

	// Send to printer
	a.statusLabel.SetText("Printing...")
	a.printBtn.Disable()

	go func() {
		err := a.printer.Print(job)

		// Update UI on main thread
		a.window.Canvas().Refresh(a.statusLabel)

		if err != nil {
			a.statusLabel.SetText(fmt.Sprintf("Print error: %v", err))
			dialog.ShowError(err, a.window)
		} else {
			a.statusLabel.SetText("Print complete!")
			if historyEntry != nil {
				a.recordTextPrint(*historyEntry)
			}
		}
		a.printBtn.Enable()
	}()
}
