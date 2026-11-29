package main

import (
	"fmt"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"nelko-print/internal/ble"
	"nelko-print/internal/printer"
)

// Threading: connecting, health checks and reconnects run in goroutines.
// Widgets may only be touched on Fyne's main thread, so those goroutines
// hand UI updates to fyne.Do (see onSession). fyne.Do runs them later, in
// order, so each re-checks its session there: an update from an attempt the
// user has since cancelled must not overwrite the newer state.
//
// Connection state, guarded by mu. Every connection attempt, disconnect and
// lost link starts a new session (session++). An attempt only takes effect
// if its session is still current when it finishes, so a slow connect that
// completes after the user pressed Cancel/Disconnect is closed instead of
// reviving the connection. Idea from allan-stampe/nelko-p21-ask-edition's
// connection sessions.
type connState struct {
	mu         sync.Mutex
	printer    *printer.Printer
	rfcomm     *printer.RFCOMMConnection // Linux classic Bluetooth link
	session    uint64
	connecting bool
}

// Connection kinds, for UI and reconnect decisions.
const (
	connClassic = "classic" // paired Bluetooth (RFCOMM / COM / cu.*)
	connBLE     = "ble"
	connPort    = "port" // manual serial port
)

// currentPrinter returns the connected printer, or nil.
func (a *App) currentPrinter() *printer.Printer {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	return a.conn.printer
}

// connectionBusy reports whether a printer is connected or connecting.
func (a *App) connectionBusy() bool {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	return a.conn.printer != nil || a.conn.connecting
}

func (a *App) sessionCurrent(id uint64) bool {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	return a.conn.session == id
}

// beginSession starts a connection attempt and returns its session id.
func (a *App) beginSession() uint64 {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	a.conn.session++
	a.conn.connecting = true
	return a.conn.session
}

// beginIdleSession starts an automatic connection attempt (the reconnect on
// app start), but only while nothing is connected or connecting: it must
// not cancel a connection the user started meanwhile.
func (a *App) beginIdleSession() (uint64, bool) {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	if a.conn.printer != nil || a.conn.connecting {
		return 0, false
	}
	a.conn.session++
	a.conn.connecting = true
	return a.conn.session, true
}

// continueSession starts the next automatic reconnect attempt after session
// prev, unless the user acted since: connecting, disconnecting or pressing
// Cancel all change the session.
func (a *App) continueSession(prev uint64) (uint64, bool) {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	if a.conn.session != prev || a.conn.printer != nil || a.conn.connecting {
		return 0, false
	}
	a.conn.session++
	a.conn.connecting = true
	return a.conn.session, true
}

// completeSession installs a finished connection if its session is still
// current; otherwise it closes it and returns false.
func (a *App) completeSession(id uint64, p *printer.Printer, link *printer.RFCOMMConnection) bool {
	a.conn.mu.Lock()
	current := a.conn.session == id
	if current {
		a.conn.printer, a.conn.rfcomm, a.conn.connecting = p, link, false
	}
	a.conn.mu.Unlock()
	if !current {
		go closeConnection(p, link)
	}
	return current
}

// failSession ends a failed attempt; false if it was already superseded.
func (a *App) failSession(id uint64) bool {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	if a.conn.session != id {
		return false
	}
	a.conn.connecting = false
	return true
}

// endSession drops the current connection (or attempt) and returns what
// needs closing.
func (a *App) endSession() (*printer.Printer, *printer.RFCOMMConnection) {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	a.conn.session++
	p, link := a.conn.printer, a.conn.rfcomm
	a.conn.printer, a.conn.rfcomm, a.conn.connecting = nil, nil, false
	return p, link
}

// closeConnection closes off the UI thread's critical path: closing a
// serial port can block in the OS driver when the link is already gone.
func closeConnection(p *printer.Printer, link *printer.RFCOMMConnection) {
	if p != nil {
		p.Close()
	}
	if link != nil {
		link.Close()
	}
}

// onSession runs fn on the main thread if session id is still current by
// then. Call it from goroutines only.
func (a *App) onSession(id uint64, fn func()) {
	fyne.Do(func() {
		if a.sessionCurrent(id) {
			fn()
		}
	})
}

// resetConnectionUI shows the disconnected state. Main thread only, like
// showConnecting and showConnected.
func (a *App) resetConnectionUI(status string) {
	a.connectBtn.SetText("Connect")
	a.connectBtn.Enable()
	a.btDeviceSelect.Enable()
	a.refreshBTBtn.Enable()
	a.bleConnectBtn.SetText("Connect")
	a.bleConnectBtn.Enable()
	a.bleScanBtn.Enable()
	a.bleDeviceSelect.Enable()
	a.manualConnectBtn.SetText("Connect")
	a.manualConnectBtn.Enable()
	a.portSelect.Enable()
	a.statusLabel.SetText(status)
	a.batteryLabel.SetText("")
	a.updatePrintButton()
}

// showConnecting puts the row being connected into its connecting state:
// its button becomes Cancel, the other rows wait.
func (a *App) showConnecting(kind, status string) {
	a.connectBtn.Disable()
	a.btDeviceSelect.Disable()
	a.refreshBTBtn.Disable()
	a.bleConnectBtn.Disable()
	a.bleScanBtn.Disable()
	a.bleDeviceSelect.Disable()
	a.manualConnectBtn.Disable()
	a.portSelect.Disable()
	switch kind {
	case connBLE:
		a.bleConnectBtn.SetText("Cancel")
		a.bleConnectBtn.Enable()
	case connClassic:
		a.connectBtn.SetText("Cancel")
		a.connectBtn.Enable()
	case connPort:
		a.manualConnectBtn.SetText("Cancel")
		a.manualConnectBtn.Enable()
	}
	a.statusLabel.SetText(status)
}

// showConnected puts the UI into the connected state for kind.
func (a *App) showConnected(kind, status string) {
	a.showConnecting(kind, status) // disables the other rows
	switch kind {                  // showConnecting enabled this row's button
	case connBLE:
		a.bleConnectBtn.SetText("Disconnect")
	case connClassic:
		a.connectBtn.SetText("Disconnect")
	case connPort:
		a.manualConnectBtn.SetText("Disconnect")
	}
	a.updatePrintButton() // print() guards against an empty label
}

// disconnect is the user pressing Disconnect or Cancel: drop the connection
// or attempt, and don't reconnect on the next start.
func (a *App) disconnect() {
	a.fyneApp.Preferences().RemoveValue(prefLastBLE)
	p, link := a.endSession()
	go closeConnection(p, link)
	a.resetConnectionUI("Disconnected")
}

// connectBluetooth handles the classic Bluetooth row's button.
func (a *App) connectBluetooth() {
	if a.connectionBusy() {
		a.disconnect()
		return
	}
	device := a.getSelectedBluetoothDevice()
	if device == nil {
		dialog.ShowError(fmt.Errorf("no Bluetooth device selected"), a.window)
		return
	}
	if err := printer.CheckRFCOMMInstalled(); err != nil {
		dialog.ShowError(err, a.window)
		return
	}
	if printer.CheckPrivilegeHelper() == "" {
		dialog.ShowError(fmt.Errorf("no privilege helper found (need pkexec or sudo)"), a.window)
		return
	}
	dev := *device
	id := a.beginSession()
	a.showConnecting(connClassic, fmt.Sprintf("Connecting to %s…", dev.Name))
	go func() {
		conn, err := printer.EstablishRFCOMM(dev.MAC, 1, func(status string) {
			a.onSession(id, func() { a.statusLabel.SetText(status) })
		})
		var p *printer.Printer
		if err == nil {
			if p, err = printer.Connect(conn.DevicePath); err != nil {
				conn.Close()
			}
		}
		if err != nil {
			if a.failSession(id) {
				a.onSession(id, func() {
					a.resetConnectionUI(fmt.Sprintf("Connection failed: %v", err))
					dialog.ShowError(fmt.Errorf("failed to connect: %v", err), a.window)
				})
			}
			return
		}
		if !a.completeSession(id, p, conn) {
			return // cancelled while connecting
		}
		a.fyneApp.Preferences().RemoveValue(prefLastBLE) // not a BLE connection
		a.onSession(id, func() {
			a.showConnected(connClassic, fmt.Sprintf("Connected to %s via %s", dev.Name, conn.DevicePath))
			a.refreshPorts()
		})
		a.startHealthMonitor(id, connClassic, dev)
	}()
}

// connectBLE handles the Bluetooth LE row's button.
func (a *App) connectBLE() {
	if a.connectionBusy() {
		a.disconnect()
		return
	}
	idx := a.bleDeviceSelect.SelectedIndex()
	if idx < 0 || idx >= len(a.bleDevices) {
		dialog.ShowError(fmt.Errorf("no Bluetooth LE printer selected - click scan first"), a.window)
		return
	}
	dev := a.bleDevices[idx]
	id := a.beginSession()
	go a.connectBLEDevice(id, dev, true)
}

// connectBLEDevice connects to a BLE printer in session id (from
// beginSession or, for automatic connects, beginIdleSession or
// continueSession) and remembers it for the next app start. It blocks, so
// call it from a goroutine. showErrors=false is for automatic (re)connects,
// which only report in the status bar. It returns whether the printer is
// now connected.
func (a *App) connectBLEDevice(id uint64, device printer.BluetoothDevice, showErrors bool) bool {
	a.onSession(id, func() {
		a.showConnecting(connBLE, fmt.Sprintf("Connecting to %s over Bluetooth LE…", device.Name))
	})
	p, err := ble.ConnectBLE(device.MAC, 20*time.Second)
	if err != nil {
		if a.failSession(id) {
			a.onSession(id, func() {
				a.resetConnectionUI(fmt.Sprintf("Connection failed: %v", err))
				if showErrors {
					dialog.ShowError(err, a.window)
				}
			})
		}
		return false
	}
	if !a.completeSession(id, p, nil) {
		return false // cancelled while connecting
	}
	a.fyneApp.Preferences().SetString(prefLastBLE, device.MAC)
	a.onSession(id, func() {
		a.showConnected(connBLE, fmt.Sprintf("Connected to %s (Bluetooth LE)", device.Name))
	})
	a.startHealthMonitor(id, connBLE, device)
	return true
}

// connectManualPort handles the manual serial port row.
func (a *App) connectManualPort() {
	if a.connectionBusy() {
		a.disconnect()
		return
	}
	port := a.portSelect.Selected
	if port == "" {
		dialog.ShowError(fmt.Errorf("no port selected"), a.window)
		return
	}
	id := a.beginSession()
	p, err := printer.Connect(port)
	if err != nil {
		a.failSession(id)
		dialog.ShowError(err, a.window)
		return
	}
	if !a.completeSession(id, p, nil) {
		return
	}
	a.fyneApp.Preferences().RemoveValue(prefLastBLE) // not a BLE connection
	a.showConnected(connPort, fmt.Sprintf("Connected to %s", port))
	a.startHealthMonitor(id, connPort, printer.BluetoothDevice{Name: port, MAC: port})
}

// Health monitor timing: liveness every few seconds, battery every minute.
const (
	healthInterval  = 5 * time.Second
	batteryInterval = time.Minute
	reconnectEvery  = 10 * time.Second
	// reconnectScan is how long each reconnect round looks for the printer
	// before connecting: connecting to one that is off only times out.
	reconnectScan = 4 * time.Second
	// lostAfterMisses unanswered battery queries in a row (asked at every
	// check once one is missed) count as a lost link.
	lostAfterMisses = 3
)

// startHealthMonitor watches the connection of session id. When the link
// is lost it resets the UI and, for Bluetooth LE, keeps trying to
// reconnect. It stops when the session ends (disconnect, new connection).
func (a *App) startHealthMonitor(id uint64, kind string, dev printer.BluetoothDevice) {
	go func() {
		var lastBattery time.Time
		misses := 0
		for a.sessionCurrent(id) {
			p := a.currentPrinter()
			if p == nil {
				return
			}
			if !p.Alive() {
				a.connectionLost(id, kind, dev)
				return
			}
			// The battery query doubles as a liveness check where Alive()
			// can't tell (Windows COM ports stay open when the printer
			// powers off). After a missed reply it asks at every check.
			// Not while printing: the printer may not answer then.
			printing := time.Now().UnixNano() < a.batteryQuietUntil.Load()
			if !printing && (misses > 0 || time.Since(lastBattery) >= batteryInterval) {
				lastBattery = time.Now()
				if b, err := p.GetBattery(); err == nil {
					misses = 0
					a.onSession(id, func() { a.showBattery(b) })
				} else if misses++; misses >= lostAfterMisses {
					a.connectionLost(id, kind, dev)
					return
				} else if misses == 2 {
					a.onSession(id, func() { a.batteryLabel.SetText("Battery: no reply") })
				}
			}
			time.Sleep(healthInterval)
		}
	}()
}

// connectionLost handles a link that dropped without the user asking. The
// health monitor's goroutine calls it.
func (a *App) connectionLost(id uint64, kind string, dev printer.BluetoothDevice) {
	if !a.sessionCurrent(id) {
		return
	}
	p, link := a.endSession()
	go closeConnection(p, link)
	a.conn.mu.Lock()
	watch := a.conn.session
	a.conn.mu.Unlock()
	if kind != connBLE {
		a.onSession(watch, func() {
			a.resetConnectionUI("⚠ Printer disconnected (link lost or powered off)")
		})
		return
	}
	// Bluetooth LE: keep the printer remembered and reconnect when it is
	// back (e.g. switched on again), until the user connects, disconnects
	// or starts another attempt (which all change the session).
	a.onSession(watch, func() {
		a.resetConnectionUI(fmt.Sprintf("⚠ %s disconnected; reconnecting when it is back…", dev.Name))
	})
	go func() {
		for {
			time.Sleep(reconnectEvery)
			if !a.sessionCurrent(watch) {
				return // the user connected or started another attempt
			}
			// Connect only once it advertises again (switched on, in range).
			if seen, err := ble.SeeBLEDevice(dev.MAC, reconnectScan); err != nil || !seen {
				continue
			}
			id, ok := a.continueSession(watch)
			if !ok {
				return // the user connected, disconnected or cancelled
			}
			if a.connectBLEDevice(id, dev, false) {
				return
			}
			// A failed attempt leaves its session current; Cancel while
			// it ran changed the session, which stops the next round.
			watch = id
			a.onSession(watch, func() {
				a.statusLabel.SetText(fmt.Sprintf("⚠ %s disconnected; reconnecting when it is back…", dev.Name))
			})
		}
	}()
}
