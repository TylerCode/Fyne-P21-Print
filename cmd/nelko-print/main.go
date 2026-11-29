package main

import (
	_ "embed"
	"fmt"
	"image"
	"io"
	"math"
	"net/url"
	"os"
	"strconv"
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
	"nelko-print/internal/library"
	"nelko-print/internal/printer"
	"nelko-print/internal/tspl"
)

//go:embed icon.png
var appIcon []byte

const (
	AppVersion = "2.0.1"
	AppName    = "Nelko P21 Print"
)

type App struct {
	fyneApp    fyne.App
	window     fyne.Window
	conn       connState   // printer connection (connection.go)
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
	// previewZoom is how much larger than actual size the preview is drawn
	// (>= 1); previewLayout sets it to fill the space below the tabs.
	previewZoom float64
	previewArea *fyne.Container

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
	statusLabel  *widget.Label
	batteryLabel *widget.Label
	connectBtn   *widget.Button
	printBtn     *widget.Button
	printing     bool // a job is being sent or printed; main thread only
	// batteryQuietUntil (UnixNano) holds off battery queries while a job is
	// sent and while the printer is still printing it (health monitor).
	batteryQuietUntil atomic.Int64
	btDeviceSelect    *widget.Select
	portSelect        *widget.Select
	manualConnectBtn  *widget.Button
	refreshBTBtn      *widget.Button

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
	fontSize      float64 // points, used when fitText is off
	fitText       bool    // pick the largest size that fits the label
	textPaddingMM float64 // clear space at the label's sides, in mm
	textAlign     string  // label.AlignLeft/Center/Right
	textFont      string  // fonts.Regular/Bold/Mono

	// Remembered settings (settings.go).
	saver               settingsSaver
	savedText           string              // Text tab text restored at start
	savedCable          *library.CableLabel // Cable tab restored at start
	textOrientationName string              // Text tab orientation dropdown value

	// Print history (history.go), set up with the Text tab widgets.
	currentTextEntry   func() textHistoryEntry
	showTextFontSize   func(float64) // shows a size on the Text tab's font slider
	applyTextEntry     func(textHistoryEntry)
	applyImageSettings func(threshold uint8, invert, autoRotate bool)
	textInvert         bool
	wordBreakOnly      bool

	// Cable mode
	cable cableTab

	// Designer mode
	designDoc  *label.Document
	sizeSelect *widget.Select // label size; set when loading a design

	tabs         *container.AppTabs
	tabItems     map[string]*container.TabItem // by title, for opening saved labels
	designCanvas *labelCanvas
	designProps  *fyne.Container
	// designTextEntry is the selected text element's text field, if any.
	designTextEntry *widget.Entry
}

func main() {
	// Any argument means command-line mode (cli.go); none opens the app.
	if args := os.Args[1:]; isCLI(args) {
		os.Exit(runCLI(args, os.Stdout, os.Stderr))
	}
	useNotoEmojiInUI() // before any widget draws text
	// A fixed ID (same as the macOS bundle ID) gives the app persistent
	// preferences, used to remember the last BLE printer.
	a := app.NewWithID(appID)
	a.SetIcon(fyne.NewStaticResource("icon.png", appIcon))
	w := a.NewWindow(fmt.Sprintf("%s v%s", AppName, AppVersion))
	// Tall enough that the Text tab's settings fit without scrolling above
	// the preview, and small enough for a 13" MacBook screen with the Dock.
	w.Resize(fyne.NewSize(1040, 800))

	nelkoApp := &App{
		fyneApp:             a,
		window:              w,
		labelSize:           tspl.Label14x40,
		density:             defaultDensity,
		threshold:           128,
		copies:              1,
		invert:              false,
		fontSize:            24,
		textFont:            fonts.Regular,
		textPaddingMM:       defaultTextPaddingMM,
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
	prefTextPadding      = "textPaddingMM" // before settings.v1 held it; read once
	defaultTextPaddingMM = 1.0
)

// Copies per print job, and the count above which the UI warns.
const (
	maxCopies       = 99
	copiesWarnAbove = 5
)

// copiesWarning asks the user to make sure before printing n copies.
func copiesWarning(n int) string {
	return fmt.Sprintf("⚠ This will print this label %d times the same. Are you sure?", n)
}

// parseCopies reads the Copies field: a whole number from 1 to maxCopies.
func parseCopies(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > maxCopies {
		return 0, fmt.Errorf("enter a number from 1 to %d", maxCopies)
	}
	return n, nil
}

// defaultDensity is the print density the app starts with (TSPL DENSITY 0-15).
const defaultDensity = 10

// setupHowToURL is the pairing/connection how-to in the original project.
const setupHowToURL = "https://github.com/TylerCode/Fyne-P21-Print#usage"

func parseURL(urlStr string) *url.URL {
	u, _ := url.Parse(urlStr)
	return u
}

func (a *App) cleanup() {
	closeConnection(a.endSession())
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
	a.btDeviceSelect.PlaceHolder = "Classic Bluetooth (paired)"
	a.refreshBTBtn = widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		go a.refreshBluetoothDevices()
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

	a.manualConnectBtn = widget.NewButton("Connect", func() {
		a.connectManualPort()
	})

	manualRefreshBtn := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		a.refreshPorts()
	})

	manualRow := container.NewBorder(
		nil, nil, nil,
		container.NewHBox(manualRefreshBtn, a.manualConnectBtn),
		a.portSelect,
	)

	// Advanced section (manual port)
	manualNote := widget.NewLabel("For a port connected outside the app, e.g. /dev/rfcomm0:")
	manualNote.Wrapping = fyne.TextWrapWord // doesn't set the panel's width
	advancedContent := container.NewVBox(
		manualNote,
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
	// print head uses, i.e. how dark the print comes out. Under the slider:
	// which end is lighter or darker, and the default.
	densitySlider := widget.NewSlider(0, 15)
	densitySlider.Value = float64(a.density)
	densitySlider.OnChanged = func(f float64) {
		a.density = int(f)
		a.settingsChanged()
	}
	densityScale := container.NewGridWithColumns(3,
		caption("Lighter", fyne.TextAlignLeading),
		caption(fmt.Sprintf("default %d", defaultDensity), fyne.TextAlignCenter),
		caption("Darker", fyne.TextAlignTrailing))

	// Copies: 1..maxCopies. Anything else marks the field invalid, says why
	// under it and blocks printing; more than copiesWarnAbove asks the user
	// to make sure.
	copiesNote := widget.NewLabel("")
	copiesNote.Wrapping = fyne.TextWrapWord
	copiesNote.Hide()
	showCopiesNote := func(text string, importance widget.Importance) {
		copiesNote.Importance = importance
		copiesNote.SetText(text)
		copiesNote.Show()
	}
	copiesEntry := widget.NewEntry()
	copiesEntry.Validator = func(s string) error {
		_, err := parseCopies(s)
		return err
	}
	copiesEntry.OnChanged = func(s string) {
		n, err := parseCopies(s)
		switch {
		case err != nil:
			a.copies = 0 // print() refuses until fixed
			showCopiesNote(fmt.Sprintf("⚠ Enter a number from 1 to %d.", maxCopies), widget.DangerImportance)
			return
		case n > copiesWarnAbove:
			showCopiesNote(copiesWarning(n), widget.WarningImportance)
		default:
			copiesNote.Hide()
		}
		a.copies = n
		a.settingsChanged()
	}
	copiesEntry.SetText(fmt.Sprint(a.copies))

	// Print button
	a.printBtn = widget.NewButton("Print", func() {
		a.print()
	})
	a.printBtn.Importance = widget.HighImportance
	a.updatePrintButton() // no printer yet: disabled, says so

	// === IMAGE TAB ===
	// Settings in the order all tabs use: content, orientation, then how it
	// prints (threshold), Invert last.
	loadBtn := widget.NewButtonWithIcon("Load image…", theme.FolderOpenIcon(), func() {
		a.loadImage()
	})

	// Auto-rotate turns an image a quarter turn when that fills the label
	// better (see imaging.RotateToFit); Original prints it as loaded.
	const imageOriginal = "Original"
	imageOrientation := widget.NewSelect([]string{library.AutoRotate, imageOriginal}, func(s string) {
		a.autoRotate = s == library.AutoRotate
		a.settingsChanged()
		a.refreshActivePreview()
	})
	if a.autoRotate {
		imageOrientation.SetSelected(library.AutoRotate)
	} else {
		imageOrientation.SetSelected(imageOriginal)
	}

	thresholdSlider := widget.NewSlider(0, 255)
	thresholdSlider.Value = float64(a.threshold)
	thresholdSlider.OnChanged = func(f float64) {
		a.threshold = uint8(f)
		a.settingsChanged()
		a.updatePreview()
	}

	invertCheck := widget.NewCheck("Invert", func(b bool) {
		a.invert = b
		a.settingsChanged()
		a.updatePreview()
	})
	invertCheck.SetChecked(a.invert)
	a.applyImageSettings = func(threshold uint8, invert, autoRotate bool) {
		if autoRotate {
			imageOrientation.SetSelected(library.AutoRotate)
		} else {
			imageOrientation.SetSelected(imageOriginal)
		}
		thresholdSlider.SetValue(float64(threshold))
		invertCheck.SetChecked(invert)
	}

	imageTab := container.NewVBox(
		loadBtn,
		widget.NewForm(
			widget.NewFormItem("Orientation", imageOrientation),
			widget.NewFormItem("Threshold", valueSlider(thresholdSlider, "%.0f")),
			widget.NewFormItem("", invertCheck),
		),
	)

	// === TEXT TAB ===
	a.textEntry = widget.NewMultiLineEntry()
	a.textEntry.SetPlaceHolder("Label text…")
	a.textEntry.SetMinRowsVisible(3)
	a.textEntry.OnChanged = func(s string) {
		a.updateTextPreview()
		a.settingsChanged()
	}
	a.textEntry.SetText(a.savedText) // remembered from the last session

	// Auto-rotate takes whichever direction fits the text larger, e.g. a
	// few short lines across a long label.
	orientationSelect := widget.NewSelect([]string{library.AutoRotate, "Horizontal", "Vertical"}, func(s string) {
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

	wordBreakCheck := widget.NewCheck("Shrink instead of splitting words", func(b bool) {
		a.wordBreakOnly = b
		a.settingsChanged()
		a.updateTextPreview()
	})
	wordBreakCheck.SetChecked(a.wordBreakOnly)

	// The font size slider is off while "fit" picks the largest size that
	// fits the label; it then shows the size the text got.
	fontSizeSlider := widget.NewSlider(3, 72)
	fontSizeSlider.Step = 0.1
	fontSizeSlider.Value = a.fontSize
	fontSizeSlider.OnChanged = func(f float64) {
		a.fontSize = f
		a.settingsChanged()
		a.updateTextPreview()
	}
	fontSizeRow, showFontSize := valueSliderShow(fontSizeSlider, "%.1f pt")
	a.showTextFontSize = showFontSize
	fitTextCheck := widget.NewCheck("Fit text size to label", func(b bool) {
		a.fitText = b
		// Shrinking instead of splitting only applies while fitting.
		if b {
			fontSizeSlider.Disable()
			wordBreakCheck.Enable()
		} else {
			fontSizeSlider.Enable()
			wordBreakCheck.Disable()
			showFontSize(a.fontSize) // back to the chosen size
		}
		a.settingsChanged()
		a.updateTextPreview()
	})
	fitTextCheck.SetChecked(a.fitText)
	if a.fitText {
		fontSizeSlider.Disable()
	} else {
		wordBreakCheck.Disable()
	}

	// Side padding keeps the text clear of the label's ends (in reading
	// direction).
	paddingSlider := widget.NewSlider(0, 10)
	paddingSlider.Step = 0.5
	paddingSlider.Value = a.textPaddingMM
	paddingSlider.OnChanged = func(v float64) {
		a.textPaddingMM = v
		a.settingsChanged()
		a.updateTextPreview()
	}

	// Alignment of the lines in reading direction. With left or right,
	// the side padding is the gap to that end of the label.
	if a.textAlign == "" {
		a.textAlign = label.AlignCenter
	}
	alignSelect := widget.NewSelect([]string{label.AlignLeft, label.AlignCenter, label.AlignRight}, func(s string) {
		a.textAlign = s
		a.settingsChanged()
		a.updateTextPreview()
	})
	alignSelect.SetSelected(a.textAlign)

	// The order all tabs use: orientation, font and size, alignment and
	// padding, Invert last (the Designer's text and the Cable tab follow it).
	textSettings := widget.NewForm(
		widget.NewFormItem("Orientation", orientationSelect),
		widget.NewFormItem("Font", fontSelect),
		widget.NewFormItem("Font size", fontSizeRow),
		widget.NewFormItem("", fitTextCheck),
		widget.NewFormItem("", wordBreakCheck),
		widget.NewFormItem("Align", alignSelect),
		widget.NewFormItem("Side padding", valueSlider(paddingSlider, "%.1f mm")),
		widget.NewFormItem("", textInvertCheck),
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
			Align:         a.textAlign,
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
		fontSizeSlider.SetValue(e.FontSize)
		fitTextCheck.SetChecked(e.FitText)
		paddingSlider.SetValue(e.PaddingMM)
		if e.Align == "" {
			e.Align = label.AlignCenter // entries saved before alignment existed
		}
		alignSelect.SetSelected(e.Align)
		textInvertCheck.SetChecked(e.Invert)
		wordBreakCheck.SetChecked(e.WordBreakOnly)
		a.textEntry.SetText(e.Text)
	}

	textTab := container.NewVBox(
		// Label-icon picker next to the text (emoji render in the preview
		// and print; Fyne's text field itself may show them as boxes).
		container.NewBorder(nil, nil, nil, a.emojiPickerButton(a.textEntry), a.textEntry),
		textSettings,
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
		// Label section: settings for what is printed, as a form like the
		// tabs' settings.
		sectionHeading("Label"),
		widget.NewForm(
			widget.NewFormItem("Size", sizeSelect),
			widget.NewFormItem("Density", container.NewVBox(valueSlider(densitySlider, "%.0f"), densityScale)),
			widget.NewFormItem("Copies", container.NewVBox(copiesEntry, copiesNote)),
		),
		// Printed labels and saved labels, side by side.
		container.NewGridWithColumns(2,
			widget.NewButtonWithIcon("History…", theme.HistoryIcon(), a.showHistory),
			widget.NewButtonWithIcon("Label library…", theme.StorageIcon(), a.showLibrary)),
		widget.NewSeparator(),
		a.printBtn,
	)

	// Right panel: draggable split between the editing tabs (top) and the
	// shared mono preview (bottom). Default gives the tabs/canvas most of the
	// height; drag the divider to resize either side.
	a.previewArea = container.New(&previewLayout{a: a}, a.previewImg)
	rightPanel := container.NewVSplit(tabs, a.previewArea)
	rightPanel.SetOffset(0.66)

	// One theme padding around the window and one inside each panel, so the
	// window edges and the gap at the divider are the same everywhere.
	// Both sides may shrink, so the window can be made narrow and the
	// divider dragged: the left panel down to leftPanelMinWidth (long
	// printer names are cut off with "…").
	content := container.NewHSplit(container.NewPadded(narrowable(leftPanel, leftPanelMinWidth)), container.NewPadded(rightPanel))
	content.SetOffset(0.38)

	return container.NewPadded(container.NewBorder(
		nil,
		container.NewBorder(nil, nil, nil, a.batteryLabel, a.statusLabel),
		nil, nil,
		content,
	))
}

// leftPanelMinWidth is how narrow the settings panel can be dragged.
const leftPanelMinWidth = 280

// refreshBluetoothDevices lists paired devices into the classic Bluetooth
// row. Listing can be slow, so call it from a goroutine; the UI is updated
// on the main thread.
func (a *App) refreshBluetoothDevices() {
	fyne.Do(func() { a.statusLabel.SetText("Scanning for paired devices…") })

	devices, err := printer.ListPairedBluetoothDevices()
	fyne.Do(func() {
		if err != nil {
			a.statusLabel.SetText(fmt.Sprintf("BT scan failed: %v", err))
			return
		}
		a.showBluetoothDevices(devices)
	})
}

// showBluetoothDevices fills the classic Bluetooth row. Main thread only.
func (a *App) showBluetoothDevices(devices []printer.BluetoothDevice) {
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
	// Platform-detected serial ports: COM* on Windows, /dev/cu.* on macOS,
	// /dev/rfcomm* and USB serial on Linux.
	var ports []string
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

// prefLastBLE stores the address of the BLE printer the app was last
// connected to. It is cleared when the user disconnects or connects another
// way, so the app only reconnects on start if it was still connected when
// it was closed.
const prefLastBLE = "lastBLEAddress"

// showBLEScanState sets the BLE dropdown's placeholder and the status line
// from the scan's goroutine.
func (a *App) showBLEScanState(placeholder, status string) {
	fyne.Do(func() {
		a.bleDeviceSelect.PlaceHolder = placeholder
		a.bleDeviceSelect.Refresh()
		a.statusLabel.SetText(status)
	})
}

// scanBLEDevices scans for BLE printers and fills the dropdown, preselecting
// the remembered printer. If nothing is connected yet it then connects by
// itself: when exactly one printer was found, or (with autoConnect, used on
// app start) when the remembered one was found. It blocks, so call it from
// a goroutine.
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
		a.showBLEScanState("Bluetooth LE: checking access…",
			"Checking Bluetooth access… if macOS asks, allow it to find printers")
	}); err != nil {
		fyne.Do(func() {
			a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: access not allowed, tap to fix"
			a.bleDeviceSelect.Refresh()
			a.statusLabel.SetText(err.Error())
			if !autoConnect { // a scan the user asked for: offer to ask again
				a.showBLEDeniedDialog()
			}
		})
		return
	}

	done := a.showScanProgress()
	a.showBLEScanState("Bluetooth LE: scanning…", "Scanning for Bluetooth LE printers…")

	devices, err := ble.ScanBLEDevices(bleScanDuration)
	done()
	if err != nil {
		a.showBLEScanState("Bluetooth LE: scan failed, tap to retry", fmt.Sprintf("BLE scan failed: %v", err))
		return
	}

	options := make([]string, len(devices))
	last := a.fyneApp.Preferences().String(prefLastBLE)
	selected := -1
	for i, d := range devices {
		options[i] = fmt.Sprintf("%s (%s)", d.Name, d.MAC)
		if last != "" && d.MAC == last {
			selected = i
		}
	}
	// Wait for the list to be in place: connecting reads it.
	fyne.DoAndWait(func() {
		a.bleDeviceSelect.PlaceHolder = "Bluetooth LE: no printer found, tap to scan"
		a.bleDevices = devices
		a.bleDeviceSelect.Options = options
		a.bleDeviceSelect.ClearSelected()
		if selected >= 0 {
			a.bleDeviceSelect.SetSelected(options[selected])
		} else if len(options) > 0 {
			a.bleDeviceSelect.SetSelected(options[0])
		}
		a.bleDeviceSelect.Refresh()
		a.statusLabel.SetText(fmt.Sprintf("Found %d Bluetooth LE printer(s)", len(devices)))
	})

	if target := autoConnectTarget(len(devices), selected, autoConnect); target >= 0 {
		// Not if connected, or if the user started a connection during
		// the scan.
		if id, ok := a.beginIdleSession(); ok {
			a.connectBLEDevice(id, devices[target], false)
		}
	}
}

// autoConnectTarget is the index of the printer to connect to by itself
// after a scan that found n printers, the remembered one at remembered (-1
// if not found), or -1 for none: the only printer found, else on app start
// the remembered one. With several printers and none remembered the user
// picks one.
func autoConnectTarget(n, remembered int, appStart bool) int {
	switch {
	case n == 1:
		return 0
	case appStart && remembered >= 0:
		return remembered
	}
	return -1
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
				fyne.Do(func() { dialog.ShowError(err, a.window) })
				return
			}
			a.scanBLEDevices(false) // waits for the answer, then scans
		}()
	}, a.window)
	d.Resize(fyne.NewSize(420, 0))
	d.Show()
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

func (a *App) loadImage() {
	a.openFile("Load image", imageExts, func(r io.Reader) error {
		img, err := imaging.Decode(r)
		if err != nil {
			return err
		}
		a.loadedImg = img
		a.sourceImg = a.imageTabSource()
		a.updatePreview()
		a.updatePrintButton()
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

// monoSettings is the threshold and invert used to turn the active tab's
// label into printer dots. The Image tab's Threshold and Invert belong to
// that tab only: the other tabs draw pure black and white, with their own
// Invert, and used to come out inverted when the Image tab's was ticked.
func (a *App) monoSettings() (threshold uint8, invert bool) {
	if a.activeTab == "Image" {
		return a.threshold, a.invert
	}
	return 128, false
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
	threshold, invert := a.monoSettings()
	mono := imaging.ToMonochrome(a.sourceImg, a.labelSize.PixelW, a.labelSize.PixelH, threshold, invert)
	preview := imaging.PreviewMonochrome(mono, a.labelSize.PixelW, a.labelSize.PixelH)

	// Show text labels landscape, the way they are read and the way the
	// Designer shows them. Loaded images are previewed as they print.
	if a.activeTab == "Text" || a.activeTab == "Cable" {
		preview = imaging.RotatePreviewForDisplay(preview)
	}

	a.showPreview(preview)
}

// showPreview displays dots (one pixel per printer dot, or nil to clear) as
// a simulated print, at actual size on the current monitor or larger to fill
// the preview area (see previewLayout).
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
	// Rendered at the zoomed size, so a larger preview stays sharp.
	zoom := max(a.previewZoom, 1)
	a.previewImg.Image = imaging.SimulatePrint(a.previewDots, wMM, hMM, pxPerMM*zoom)
	// Fyne draws one unit as Scale() physical pixels, so this is actual size.
	actual := fyne.NewSize(float32(wMM*pxPerMM)/scale, float32(hMM*pxPerMM)/scale)
	if actual != a.previewImg.MinSize() {
		a.previewImg.SetMinSize(actual)
		if a.previewArea != nil { // the first render runs while buildUI does
			a.previewArea.Refresh() // lay out (and zoom) for the new size
		}
	}
	a.previewImg.Refresh()
}

// previewLayout shows the preview as large as fits its area, but never
// smaller than actual size (the image's MinSize). The zoom is rounded to
// 5 % steps, so resizing doesn't re-render on every pixel.
type previewLayout struct{ a *App }

const maxPreviewZoom = 8

func (l *previewLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	pad := 2 * theme.Padding()
	return objects[0].MinSize().AddWidthHeight(pad, pad)
}

func (l *previewLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	img, actual := objects[0], objects[0].MinSize()
	if actual.Width <= 0 || actual.Height <= 0 {
		return
	}
	pad := 2 * theme.Padding()
	zoom := math.Min(float64((size.Width-pad)/actual.Width), float64((size.Height-pad)/actual.Height))
	zoom = math.Min(math.Max(math.Floor(zoom*20)/20, 1), maxPreviewZoom)
	shown := fyne.NewSize(actual.Width*float32(zoom), actual.Height*float32(zoom))
	img.Resize(shown)
	img.Move(fyne.NewPos((size.Width-shown.Width)/2, (size.Height-shown.Height)/2))

	a := l.a
	if zoom != a.previewZoom {
		a.previewZoom = zoom
		// Re-render after this layout pass; meanwhile the old image is
		// scaled to the new size. Queued from a goroutine so it never runs
		// inside this call: before the app runs, fyne.Do on the main
		// goroutine runs at once, and a render here (which can lay out
		// again while holding previewMu) deadlocked the start.
		go fyne.Do(func() {
			a.previewMu.Lock()
			defer a.previewMu.Unlock()
			if a.previewDots != nil {
				a.renderPreviewLocked()
			}
		})
	}
}

// watchPreviewScreen re-renders the preview when the window moves to a
// monitor with a different pixel density or scale, keeping it actual size.
// It runs in its own goroutine and checks on the main thread.
func (a *App) watchPreviewScreen() {
	for range time.Tick(time.Second) {
		fyne.Do(func() {
			pxPerMM, scale := screenPxPerMM(), a.window.Canvas().Scale()
			a.previewMu.Lock()
			if (pxPerMM > 0 && pxPerMM != a.previewPxPerMM) || scale != a.previewScale {
				a.renderPreviewLocked()
			}
			a.previewMu.Unlock()
		})
	}
}

// textOrientation maps the Text tab's dropdown to an imaging.Orientation.
// The dropdown names orientation as the label is read (landscape, like the
// Designer canvas): "Horizontal" runs the text along the label's length.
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

	// Same options as a saved text label and the CLI (TextLabel.Options).
	t := library.TextLabel{
		Text: text, Orientation: a.textOrientationName, FontName: a.textFont,
		FitText: a.fitText, FontSize: a.fontSize, Invert: a.textInvert,
		WordBreakOnly: a.wordBreakOnly, PaddingMM: a.textPaddingMM, Align: a.textAlign,
	}
	img, err := imaging.RenderTextWithOptions(text, a.labelSize.PixelW, a.labelSize.PixelH, t.Options())
	if err != nil {
		return
	}
	if a.fitText && a.showTextFontSize != nil { // the size fitting picked
		a.showTextFontSize(imaging.FittedFontSize(text, a.labelSize.PixelW, a.labelSize.PixelH, t.Options()))
	}

	a.sourceImg = img
	a.updatePreview()
	a.updatePrintButton()
}

// updatePrintButton enables Print while a printer is connected and no job
// is being printed, and labels it accordingly. Main thread only.
func (a *App) updatePrintButton() {
	if a.printBtn == nil { // widget callbacks fire while buildUI runs
		return
	}
	// The label says why Print is off.
	switch {
	case a.printing:
		a.printBtn.SetText("Printing…")
		a.printBtn.Disable()
	case a.currentPrinter() == nil:
		a.printBtn.SetText("Print (please connect a printer)")
		a.printBtn.Disable()
	default:
		a.printBtn.SetText("Print")
		a.printBtn.Enable()
	}
}

// printDuration estimates how long the printer takes for copies labels of
// size once the job is sent: about 20 mm/s plus a second per label.
func printDuration(size tspl.LabelSize, copies int) time.Duration {
	perLabel := time.Second + time.Duration(size.Height/20*float64(time.Second))
	return time.Duration(copies) * perLabel
}

// waitUntilPrinted returns once the printer has finished the job just sent.
// The printer ignores a job that arrives while it prints, so Print must
// stay off until then. It asks the printer (TSPL status); if the printer
// doesn't answer, it waits for the estimate. It never waits longer than
// twice the estimate plus 10 s.
func waitUntilPrinted(p *printer.Printer, estimate time.Duration) {
	const poll = 500 * time.Millisecond
	start := time.Now()
	limit := 2*estimate + 10*time.Second
	// Right after sending, the printer may not have started yet and still
	// report ready; only trust "ready" once it was seen printing or the
	// first label should be out.
	minWait := min(estimate, 3*time.Second)
	sawPrinting := false
	for time.Since(start) < limit {
		time.Sleep(poll)
		s, err := p.Status()
		if err != nil { // no status support (or a link problem)
			if rest := estimate - time.Since(start); rest > 0 {
				time.Sleep(rest)
			}
			return
		}
		if s&printer.StatusPrinting != 0 {
			sawPrinting = true
		} else if sawPrinting || time.Since(start) >= minWait {
			return
		}
	}
}

func (a *App) print() {
	if a.printing {
		return // one job at a time
	}
	// Capture the printer once: a disconnect while printing must not leave
	// the print goroutine with a nil printer.
	p := a.currentPrinter()
	if p == nil {
		dialog.ShowError(fmt.Errorf("not connected to printer"), a.window)
		return
	}

	if a.sourceImg == nil {
		dialog.ShowError(fmt.Errorf("no image loaded"), a.window)
		return
	}
	if a.copies < 1 || a.copies > maxCopies {
		dialog.ShowError(fmt.Errorf("enter a number of copies from 1 to %d", maxCopies), a.window)
		return
	}

	// Convert image to bitmap
	threshold, invert := a.monoSettings()
	bitmap := imaging.ToMonochrome(a.sourceImg, a.labelSize.PixelW, a.labelSize.PixelH, threshold, !invert)

	// Build print job
	job := tspl.BuildPrintJob(a.labelSize, a.density, bitmap, a.copies)

	// Every print goes into the history once it succeeds (captured now,
	// before the user changes anything).
	historyItem, historyErr := a.currentLibraryItem("")

	// Send to printer
	a.statusLabel.SetText("Printing…")
	a.printing = true
	a.updatePrintButton()
	a.batteryQuietUntil.Store(math.MaxInt64)
	estimate := printDuration(a.labelSize, a.copies)

	go func() {
		err := p.Print(job)
		if err == nil {
			waitUntilPrinted(p, estimate) // Print stays off meanwhile
		}
		a.batteryQuietUntil.Store(time.Now().Add(5 * time.Second).UnixNano())

		fyne.Do(func() {
			if err != nil {
				a.statusLabel.SetText(fmt.Sprintf("Print error: %v", err))
				dialog.ShowError(err, a.window)
			} else {
				a.statusLabel.SetText("Print complete!")
				if historyErr == nil {
					a.recordPrint(historyItem)
				}
			}
			a.printing = false
			a.updatePrintButton()
		})
	}()
}
