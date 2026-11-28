package main

// Command-line mode (TylerCode/Fyne-P21-Print issue #9): print labels
// without opening the window, e.g.
//
//	nelko-print --template small --text "Hello World!"
//
// Any argument starts command-line mode; without arguments the app opens.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"nelko-print/internal/ble"
	"nelko-print/internal/fonts"
	"nelko-print/internal/imaging"
	"nelko-print/internal/label"
	"nelko-print/internal/library"
	"nelko-print/internal/printer"
	"nelko-print/internal/selfspawn"
	"nelko-print/internal/tspl"
)

// appID is the app's identifier (Fyne preferences, macOS bundle ID).
const appID = "io.github.fyne-p21-print"

// isCLI reports whether the arguments ask for command-line mode. macOS
// may pass a "-psn_…" argument when launching the app from Finder.
func isCLI(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-psn_") {
			return true
		}
	}
	return false
}

type cliOptions struct {
	template, text, image, design, output, printer string
	size, font                                     string
	fontSize                                       float64
	copies, density                                int
	listTemplates, listPrinters, version           bool
}

// runCLI runs command-line mode and returns the process exit code.
func runCLI(args []string, stdout, stderr io.Writer) int {
	var o cliOptions
	fs := flag.NewFlagSet("nelko-print", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.template, "template", "", "saved label from the app's Label library to print (see --list-templates)")
	fs.StringVar(&o.text, "text", "", "text to print; with --template it replaces the template's text")
	fs.StringVar(&o.image, "image", "", "print an image file (PNG, JPG, GIF, BMP, WebP)")
	fs.StringVar(&o.design, "design", "", "print a Designer file (.nlbl)")
	fs.StringVar(&o.output, "output", "", "write the label to this PNG file instead of printing")
	fs.StringVar(&o.printer, "printer", "auto", `printer: "auto" (last used Bluetooth LE printer, else the first found), "ble", "ble:ADDRESS", or a serial port such as /dev/cu.… or COM3`)
	fs.StringVar(&o.size, "size", "", "label size, e.g. 14x40mm (default: the template's or the app's current size)")
	fs.StringVar(&o.font, "font", fonts.Regular, "font for --text without a template: Regular, Bold or Mono")
	fs.Float64Var(&o.fontSize, "font-size", 0, "font size in points for --text without a template (default: fit the label)")
	fs.IntVar(&o.copies, "copies", 0, "number of copies (default: the app's setting, else 1)")
	fs.IntVar(&o.density, "density", -1, "print density 0-15 (default: the app's setting, else 10)")
	fs.BoolVar(&o.listTemplates, "list-templates", false, "list the saved labels usable with --template")
	fs.BoolVar(&o.listPrinters, "list-printers", false, "list printers (Bluetooth LE scan and serial ports)")
	fs.BoolVar(&o.version, "version", false, "print the version")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s %s – print labels on a Nelko P21 from the command line.\n\n", AppName, AppVersion)
		fmt.Fprintln(stderr, "Usage:\n  nelko-print --template NAME [--text TEXT] [options]")
		fmt.Fprintln(stderr, "  nelko-print --text TEXT [options]")
		fmt.Fprintln(stderr, "  nelko-print --image FILE | --design FILE [options]")
		fmt.Fprintln(stderr, "\nWithout arguments the app window opens.\n\nOptions:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected argument %q (put text in quotes after --text)\n", fs.Arg(0))
		return 2
	}

	if o.version {
		fmt.Fprintf(stdout, "%s %s\n", AppName, AppVersion)
		return 0
	}
	prefs := readAppPrefs()
	lib := cliLibrary(prefs)
	if o.listTemplates {
		for _, it := range lib.Items {
			fmt.Fprintf(stdout, "%-20s %s\n", it.Name, libraryDetail(it))
		}
		return 0
	}
	if o.listPrinters {
		return withBluetooth(stderr, func() int { return listPrinters(stdout, stderr) })
	}

	img, size, err := o.render(lib, prefs)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if o.output != "" {
		if err := writePNG(o.output, img); err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		fmt.Fprintf(stderr, "Wrote %s (%s label)\n", o.output, size.Name)
		return 0
	}

	copies, density := o.copies, o.density
	if density < -1 || density > 15 { // -1: not given
		fmt.Fprintln(stderr, "error: --density must be from 0 to 15")
		return 2
	}
	if copies <= 0 {
		copies = prefs.settings.Copies
	}
	if copies <= 0 {
		copies = 1
	}
	if copies > maxCopies {
		fmt.Fprintf(stderr, "error: --copies must be from 1 to %d\n", maxCopies)
		return 2
	}
	if density < 0 || density > 15 {
		density = defaultDensity
		if prefs.settings.Density >= 0 && prefs.settings.Density <= 15 && prefs.loaded {
			density = prefs.settings.Density
		}
	}
	// Same conversion as the app's Print button.
	bitmap := imaging.ToMonochrome(img, size.PixelW, size.PixelH, 128, true)
	job := tspl.BuildPrintJob(size, density, bitmap, copies)

	print := func() int {
		if err := printJob(o.printer, prefs, job, stderr); err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		fmt.Fprintf(stderr, "Printed %d label(s) (%s)\n", copies, size.Name)
		return 0
	}
	if isSerialTarget(o.printer) {
		return print()
	}
	return withBluetooth(stderr, print)
}

// render produces the label image (portrait print buffer) and its size.
func (o cliOptions) render(lib library.Library, prefs appPrefs) (image.Image, tspl.LabelSize, error) {
	size := tspl.Label14x40
	if s, ok := findSize(prefs.settings.LabelSize); ok {
		size = s
	}
	sources := 0
	for _, s := range []string{o.template, o.image, o.design} {
		if s != "" {
			sources++
		}
	}
	if sources > 1 {
		return nil, size, errors.New("use only one of --template, --image and --design")
	}
	if o.text != "" && (o.image != "" || o.design != "") {
		return nil, size, errors.New("--text works alone or with --template, not with --image or --design")
	}
	if sources == 0 && o.text == "" {
		return nil, size, errors.New("nothing to print: give --text, --template, --image or --design (see --help)")
	}
	explicit := func(fallback tspl.LabelSize) (tspl.LabelSize, error) {
		if o.size == "" {
			return fallback, nil
		}
		s, ok := findSize(o.size)
		if !ok {
			names := make([]string, len(tspl.AllSizes))
			for i, s := range tspl.AllSizes {
				names[i] = s.Name
			}
			return fallback, fmt.Errorf("unknown label size %q (use one of %s)", o.size, strings.Join(names, ", "))
		}
		return s, nil
	}

	switch {
	case o.template != "":
		it, ok := lib.Find(o.template)
		if !ok {
			return nil, size, fmt.Errorf("no saved label named %q (see --list-templates)", o.template)
		}
		s, err := explicit(it.Size(size))
		if err != nil {
			return nil, s, err
		}
		img, err := it.Render(s, o.text)
		return img, s, err
	case o.design != "":
		data, err := os.ReadFile(o.design)
		if err != nil {
			return nil, size, err
		}
		doc, err := label.UnmarshalDocument(data)
		if err != nil {
			return nil, size, err
		}
		fallback := size
		if s, ok := findSize(doc.LabelSize); ok {
			fallback = s
		}
		s, err := explicit(fallback)
		if err != nil {
			return nil, s, err
		}
		return label.Render(doc, s), s, nil
	case o.image != "":
		s, err := explicit(size)
		if err != nil {
			return nil, s, err
		}
		img, err := imaging.LoadImage(o.image)
		if err != nil {
			return nil, s, err
		}
		return imaging.RotateToFit(img, s.PixelW, s.PixelH), s, nil
	}
	// Plain --text.
	s, err := explicit(size)
	if err != nil {
		return nil, s, err
	}
	font := ""
	for _, f := range fonts.Names {
		if strings.EqualFold(f, o.font) {
			font = f
		}
	}
	if font == "" {
		return nil, s, fmt.Errorf("unknown font %q (use Regular, Bold or Mono)", o.font)
	}
	t := library.TextLabel{
		Text: o.text, Orientation: "Horizontal", FontName: font,
		FitText: o.fontSize <= 0, FontSize: o.fontSize, WordBreakOnly: true, PaddingMM: defaultTextPaddingMM,
	}
	img, err := imaging.RenderTextWithOptions(t.Text, s.PixelW, s.PixelH, t.Options())
	return img, s, err
}

func findSize(name string) (tspl.LabelSize, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, s := range tspl.AllSizes {
		if strings.ToLower(s.Name) == name || strings.TrimSuffix(strings.ToLower(s.Name), "mm") == name {
			return s, true
		}
	}
	return tspl.LabelSize{}, false
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// appPrefs is what the CLI reads from the app's preferences (read-only).
type appPrefs struct {
	loaded   bool
	settings savedSettings
	library  string
	hasLib   bool
	lastBLE  string
}

// prefsPath is where Fyne stores the app's preferences.json.
// NELKO_PRINT_PREFS overrides it (for tests and scripting).
func prefsPath() string {
	if p := os.Getenv("NELKO_PRINT_PREFS"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	var root string
	switch runtime.GOOS {
	case "darwin":
		root = filepath.Join(home, "Library", "Preferences", "fyne")
	case "windows":
		root = filepath.Join(home, "AppData", "Roaming", "fyne")
	default:
		dir, _ := os.UserConfigDir()
		root = filepath.Join(dir, "fyne")
	}
	return filepath.Join(root, appID, "preferences.json")
}

func readAppPrefs() appPrefs {
	var p appPrefs
	data, err := os.ReadFile(prefsPath())
	if err != nil {
		return p
	}
	var raw map[string]any
	if json.Unmarshal(data, &raw) != nil {
		return p
	}
	if s, ok := raw[prefSettings].(string); ok && json.Unmarshal([]byte(s), &p.settings) == nil {
		p.loaded = true
	}
	p.library, p.hasLib = raw[prefLibrary].(string)
	p.lastBLE, _ = raw[prefLastBLE].(string)
	return p
}

// cliLibrary is the app's label library, or the starter templates if the
// app hasn't created one yet.
func cliLibrary(p appPrefs) library.Library {
	if !p.hasLib {
		return library.Starters()
	}
	l, _ := library.Parse(p.library)
	return l
}

// withBluetooth runs fn where Bluetooth may be used. On macOS the process
// first relaunches itself as its own responsible app (see selfspawn), so
// macOS applies this app's Bluetooth permission instead of the terminal's.
func withBluetooth(stderr io.Writer, fn func() int) int {
	if !selfspawn.Needed() {
		// Bluetooth needs the macOS event loop running (see
		// ble.RunWithMainLoop); this exits the process when fn is done.
		ble.RunWithMainLoop(fn)
	}
	code, err := selfspawn.Run()
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return code
}

func isSerialTarget(target string) bool {
	t := strings.ToLower(target)
	return t != "" && t != "auto" && t != "ble" && !strings.HasPrefix(t, "ble:")
}

func listPrinters(stdout, stderr io.Writer) int {
	if ports, err := printer.ListSerialPorts(); err == nil {
		for _, p := range ports {
			fmt.Fprintf(stdout, "serial  %s\n", p)
		}
	}
	devs, err := scanBLE(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "Bluetooth LE:", err)
		return 1
	}
	for _, d := range devs {
		fmt.Fprintf(stdout, "ble     %-20s --printer ble:%s\n", d.Name, d.MAC)
	}
	return 0
}

func scanBLE(stderr io.Writer) ([]printer.BluetoothDevice, error) {
	if err := ble.WaitForBLEPermission(func() {
		// After an update macOS may take a few seconds to re-check the
		// permission without asking, so don't claim a prompt is showing.
		fmt.Fprintln(stderr, "Checking Bluetooth access… if macOS asks, allow it for Nelko P21 Print.")
	}); err != nil {
		return nil, err
	}
	fmt.Fprintln(stderr, "Scanning for Bluetooth LE printers…")
	return ble.ScanBLEDevices(bleScanDuration)
}

// printJob sends job to the printer chosen by target.
func printJob(target string, prefs appPrefs, job []byte, stderr io.Writer) error {
	var p *printer.Printer
	var err error
	if isSerialTarget(target) {
		fmt.Fprintf(stderr, "Connecting to %s…\n", target)
		p, err = printer.Connect(target)
	} else {
		p, err = connectBLEForCLI(target, prefs, stderr)
	}
	if err != nil {
		return err
	}
	defer p.Close()
	if err := p.Print(job); err != nil {
		return err
	}
	// The printer buffers the job; give Bluetooth time to deliver it before
	// the connection closes.
	time.Sleep(3 * time.Second)
	return nil
}

func connectBLEForCLI(target string, prefs appPrefs, stderr io.Writer) (*printer.Printer, error) {
	want := ""
	switch t := strings.ToLower(target); {
	case strings.HasPrefix(t, "ble:"):
		want = target[4:]
	case t == "auto":
		want = prefs.lastBLE // the printer the app was last connected to
	}
	devs, err := scanBLE(stderr)
	if err != nil {
		return nil, err
	}
	var dev *printer.BluetoothDevice
	for i := range devs {
		if want == "" || strings.EqualFold(devs[i].MAC, want) {
			dev = &devs[i]
			break
		}
	}
	if dev == nil && want != "" && strings.ToLower(target) == "auto" && len(devs) > 0 {
		dev = &devs[0] // last used printer not around: take the first found
	}
	if dev == nil {
		if strings.HasPrefix(strings.ToLower(target), "ble:") {
			return nil, fmt.Errorf("printer %s not found over Bluetooth LE: is it switched on and nearby? (--list-printers shows what is found)", want)
		}
		return nil, errors.New("no printer found over Bluetooth LE: is the P21 switched on and nearby? (--list-printers shows what is found)")
	}
	fmt.Fprintf(stderr, "Connecting to %s…\n", dev.Name)
	return ble.ConnectBLE(dev.MAC, 20*time.Second)
}
