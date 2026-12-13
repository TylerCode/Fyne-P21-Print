package main

import (
	"errors"
	"fmt"
	"image"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nelko-print/internal/imaging"
	"nelko-print/internal/label"
	"nelko-print/internal/printer"
	"nelko-print/internal/tspl"
)

const (
	AppVersion = "1.3.0"
	AppName    = "Nelko P21 Print"
)

type App struct {
	fyneApp    fyne.App
	window     fyne.Window
	printer    *printer.Printer
	rfcommConn *printer.RFCOMMConnection
	imageImg   image.Image // picture loaded on the Image tab
	previewImg *canvas.Image
	activeTab  string // which tab Print should print

	// Settings
	labelSize tspl.LabelSize
	density   int
	threshold uint8
	copies    int
	invert    bool

	// Widgets that need updating
	statusLabel      *widget.Label
	connectBtn       *widget.Button
	manualConnectBtn *widget.Button
	batteryLabel     *widget.Label
	printBtn         *widget.Button
	btDeviceSelect   *widget.Select
	portSelect       *widget.Select
	refreshBTBtn     *widget.Button

	// Bluetooth devices cache
	btDevices []printer.BluetoothDevice

	// Text mode
	textEntry     *widget.Entry
	orientation   imaging.Orientation
	fontSize      float64
	textInvert    bool
	wordBreakOnly bool

	// Designer mode
	designDoc    *label.Document
	designCanvas *labelCanvas
	designProps  *fyne.Container

	// Connection health monitor
	healthStop chan struct{}
	batteryOK  bool // printer answered a battery query at connect
	connName   string

	printing atomic.Bool
}

// Tab names (also used to know what Print should print).
const (
	tabImage    = "Image"
	tabText     = "Text"
	tabDesigner = "Designer"
)

func main() {
	a := app.New()
	w := a.NewWindow(fmt.Sprintf("%s v%s", AppName, AppVersion))
	w.Resize(fyne.NewSize(720, 660))

	nelkoApp := &App{
		fyneApp:       a,
		window:        w,
		labelSize:     tspl.Label14x40,
		density:       10,
		threshold:     128,
		copies:        1,
		invert:        false,
		fontSize:      24,
		orientation:   imaging.Horizontal,
		textInvert:    false,
		wordBreakOnly: false,
		designDoc:     &label.Document{},
		activeTab:     tabImage,
	}

	// Set up menu
	w.SetMainMenu(nelkoApp.buildMenu())
	w.SetContent(nelkoApp.buildUI())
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

	return fyne.NewMainMenu(helpMenu)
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

func parseURL(urlStr string) *url.URL {
	u, _ := url.Parse(urlStr)
	return u
}

func (a *App) cleanup() {
	a.stopHealthMonitor()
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

	// === BLUETOOTH CONNECTION SECTION ===
	btLabel := widget.NewLabel("Bluetooth Printer:")
	a.btDeviceSelect = widget.NewSelect([]string{}, func(s string) {})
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

	// === MANUAL PORT SECTION (collapsible/advanced) ===
	a.portSelect = widget.NewSelect([]string{}, func(s string) {})
	a.refreshPorts()

	a.manualConnectBtn = widget.NewButton("Connect Port", func() {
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
	advancedContent := container.NewVBox(
		widget.NewLabel("Manual Port (if already connected):"),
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
				if a.designCanvas != nil {
					a.designCanvas.SetSize(size)
				}
				a.refreshPreview()
				break
			}
		}
	})
	sizeSelect.SetSelected(a.labelSize.Name)

	densitySlider := widget.NewSlider(0, 15)
	densitySlider.Value = float64(a.density)
	densitySlider.OnChanged = func(f float64) {
		a.density = int(f)
	}

	copiesEntry := widget.NewEntry()
	copiesEntry.SetText("1")
	copiesEntry.OnChanged = func(s string) {
		var n int
		fmt.Sscanf(s, "%d", &n)
		if n > 0 {
			a.copies = n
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
		a.refreshPreview()
	}

	invertCheck := widget.NewCheck("Invert", func(b bool) {
		a.invert = b
		a.refreshPreview()
	})

	loadBtn := widget.NewButton("Load Image", func() {
		a.loadImage()
	})

	imageSettings := widget.NewForm(
		widget.NewFormItem("Threshold", thresholdSlider),
		widget.NewFormItem("", invertCheck),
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
		a.refreshPreview()
	}

	orientationSelect := widget.NewSelect([]string{"Horizontal", "Vertical"}, func(s string) {
		if s == "Vertical" {
			a.orientation = imaging.Vertical
		} else {
			a.orientation = imaging.Horizontal
		}
		a.refreshPreview()
	})
	orientationSelect.SetSelected("Horizontal")

	fontSizeSlider := widget.NewSlider(4, 72) // Reduced min from 8 to 4
	fontSizeSlider.Value = a.fontSize
	fontSizeSlider.OnChanged = func(f float64) {
		a.fontSize = f
		a.refreshPreview()
	}

	textInvertCheck := widget.NewCheck("Invert", func(b bool) {
		a.textInvert = b
		a.refreshPreview()
	})

	wordBreakCheck := widget.NewCheck("Break on space only", func(b bool) {
		a.wordBreakOnly = b
		a.refreshPreview()
	})

	textSettings := widget.NewForm(
		widget.NewFormItem("Orientation", orientationSelect),
		widget.NewFormItem("Font Size", fontSizeSlider),
		widget.NewFormItem("", textInvertCheck),
		widget.NewFormItem("", wordBreakCheck),
	)

	textTab := container.NewVBox(
		a.textEntry,
		textSettings,
	)

	// === TABS ===
	tabs := container.NewAppTabs(
		container.NewTabItem("Image", imageTab),
		container.NewTabItem("Text", textTab),
		container.NewTabItem("Designer", a.buildDesignerTab()),
	)
	tabs.OnSelected = func(ti *container.TabItem) {
		a.activeTab = ti.Text
		a.refreshPreview()
	}

	// Preview
	a.previewImg = canvas.NewImageFromImage(nil)
	a.previewImg.SetMinSize(fyne.NewSize(150, 160))
	a.previewImg.FillMode = canvas.ImageFillContain

	// Left panel - Connection and Settings
	leftPanel := container.NewVBox(
		btLabel,
		btRow,
		widget.NewSeparator(),
		widget.NewAccordion(
			widget.NewAccordionItem("Advanced", advancedContent),
		),
		widget.NewSeparator(),
		widget.NewLabel("Label Size"),
		sizeSelect,
		widget.NewLabel("Density"),
		densitySlider,
		widget.NewLabel("Copies"),
		copiesEntry,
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
		container.NewHBox(a.statusLabel, layout.NewSpacer(), a.batteryLabel),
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

	a.btDeviceSelect.Options = options
	if len(options) > 0 {
		// Try to auto-select a Nelko device if present
		selectedIdx := 0
		for i, d := range devices {
			if strings.Contains(strings.ToLower(d.Name), "nelko") ||
				strings.Contains(strings.ToLower(d.Name), "p21") {
				selectedIdx = i
				break
			}
		}
		a.btDeviceSelect.SetSelected(options[selectedIdx])
	}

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

		a.onConnected(p, device.Name)
		a.connectBtn.SetText("Disconnect")
		a.connectBtn.Enable()

		// Refresh ports list to show the new device
		a.refreshPorts()
	}()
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

	a.onConnected(p, port)
	// Toggle this button's own label (it used to rename the Bluetooth
	// Connect button instead).
	a.manualConnectBtn.SetText("Disconnect")
	a.connectBtn.Disable()
}

// onConnected finishes either kind of connection.
func (a *App) onConnected(p *printer.Printer, name string) {
	a.printer = p
	a.connName = name
	a.statusLabel.SetText(fmt.Sprintf("Connected to %s", name))

	a.batteryOK = false
	if batt, err := p.GetBattery(); err == nil {
		a.batteryOK = true
		a.batteryLabel.SetText(fmt.Sprintf("Battery: %d%%", batt))
	}

	// Connected: allow printing. print() guards against an empty label.
	if !a.printing.Load() {
		a.printBtn.Enable()
	}
	a.startHealthMonitor()
}

// startHealthMonitor watches the connection and warns when it drops.
// Linux/macOS: the serial device node disappears when Bluetooth drops.
// Windows: a Bluetooth COM port never disappears, so instead we ask the
// printer for its battery level every 15 s (skipped while printing) and warn
// after two misses in a row. Only used if the printer answered at connect.
func (a *App) startHealthMonitor() {
	a.stopHealthMonitor()
	stop := make(chan struct{})
	a.healthStop = stop
	p := a.printer
	usePoll := runtime.GOOS == "windows" && a.batteryOK
	interval := 5 * time.Second
	if usePoll {
		interval = 15 * time.Second
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		misses := 0
		warned := false
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			if p == nil || a.printer != p {
				return
			}
			if !usePoll {
				if !p.Alive() {
					a.statusLabel.SetText("⚠ Printer disconnected (Bluetooth link lost / powered off)")
				}
				continue
			}
			if a.printing.Load() {
				continue
			}
			level, busy, err := p.PollBattery()
			if busy {
				continue
			}
			if err != nil {
				misses++
				if misses >= 2 && !warned {
					warned = true
					a.batteryLabel.SetText("")
					a.statusLabel.SetText("⚠ Printer not responding (powered off or out of range?)")
				}
				continue
			}
			misses = 0
			a.batteryLabel.SetText(fmt.Sprintf("Battery: %d%%", level))
			if warned {
				warned = false
				a.statusLabel.SetText(fmt.Sprintf("Connected to %s", a.connName))
			}
		}
	}()
}

func (a *App) stopHealthMonitor() {
	if a.healthStop != nil {
		close(a.healthStop)
		a.healthStop = nil
	}
}

func (a *App) disconnect() {
	a.stopHealthMonitor()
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
	a.connectBtn.Enable()
	a.manualConnectBtn.SetText("Connect Port")
	a.btDeviceSelect.Enable()
	a.refreshBTBtn.Enable()
	a.statusLabel.SetText("Disconnected")
	a.batteryLabel.SetText("")
	a.printBtn.Disable()
}

func (a *App) loadImage() {
	fd := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, a.window)
			return
		}
		if reader == nil {
			return
		}
		defer reader.Close()

		img, _, err := image.Decode(reader)
		if err != nil {
			dialog.ShowError(err, a.window)
			return
		}

		a.imageImg = img
		a.refreshPreview()
	}, a.window)

	fd.SetFilter(storage.NewExtensionFileFilter([]string{".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp"}))
	fd.Show()
}

var errNothingToPrint = errors.New("nothing to print")

// renderLabel renders the active tab's label. Preview and Print both use it,
// so Print always matches what's shown. (Previously all three tabs shared one
// image, so Print sent whichever tab last updated it, and clearing the text
// box left the old text ready to print.) rotate says whether the preview
// should be turned to landscape for display.
func (a *App) renderLabel() (img image.Image, rotate bool, err error) {
	switch a.activeTab {
	case tabText:
		if strings.TrimSpace(a.textEntry.Text) == "" {
			return nil, false, fmt.Errorf("%w: type some text on the Text tab", errNothingToPrint)
		}
		img, err = imaging.RenderTextWithOptions(a.textEntry.Text, a.labelSize.PixelW, a.labelSize.PixelH, imaging.TextOptions{
			FontSize:      a.fontSize,
			Orientation:   a.orientation,
			Invert:        a.textInvert,
			WordBreakOnly: a.wordBreakOnly,
		})
		return img, a.orientation == imaging.Vertical, err
	case tabDesigner:
		if a.designDoc == nil || len(a.designDoc.Elements) == 0 {
			return nil, true, fmt.Errorf("%w: the design is empty", errNothingToPrint)
		}
		return label.Render(a.designDoc, a.labelSize), true, nil
	default:
		if a.imageImg == nil {
			return nil, false, fmt.Errorf("%w: no image loaded", errNothingToPrint)
		}
		return a.imageImg, false, nil
	}
}

// toMono converts a rendered label to 1-bit. The Image tab's threshold and
// invert only apply to photos; text and designs are already black and white
// and have their own invert options. forPrinter flips bits to the printer's
// convention.
func (a *App) toMono(img image.Image, forPrinter bool) []byte {
	thr, inv := uint8(128), false
	if a.activeTab == tabImage {
		thr, inv = a.threshold, a.invert
	}
	if forPrinter {
		inv = !inv
	}
	return imaging.ToMonochrome(img, a.labelSize.PixelW, a.labelSize.PixelH, thr, inv)
}

func (a *App) refreshPreview() {
	if a.previewImg == nil {
		return
	}
	img, rotate, err := a.renderLabel()
	if err != nil {
		a.previewImg.Image = nil
		a.previewImg.Refresh()
		return
	}
	prev := imaging.PreviewMonochrome(a.toMono(img, false), a.labelSize.PixelW, a.labelSize.PixelH)
	if rotate {
		prev = imaging.RotatePreviewForDisplay(prev)
	}
	a.previewImg.Image = prev
	a.previewImg.Refresh()
}

func (a *App) print() {
	// Capture the printer now: a.printer can be set to nil by Disconnect
	// while the print goroutine runs.
	p := a.printer
	if p == nil {
		dialog.ShowError(fmt.Errorf("not connected to printer"), a.window)
		return
	}

	img, _, err := a.renderLabel()
	if err != nil {
		dialog.ShowError(err, a.window)
		return
	}
	job := tspl.BuildPrintJob(a.labelSize, a.density, a.toMono(img, true), a.copies)

	a.statusLabel.SetText("Printing...")
	a.printBtn.Disable()
	a.printing.Store(true)

	go func() {
		err := p.Print(job)
		a.printing.Store(false)

		if err != nil {
			a.statusLabel.SetText(fmt.Sprintf("Print error: %v", err))
			dialog.ShowError(err, a.window)
		} else {
			a.statusLabel.SetText("Print complete!")
		}
		if a.printer != nil {
			a.printBtn.Enable()
		}
	}()
}
