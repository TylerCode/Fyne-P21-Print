# Patched copy of tinygo.org/x/bluetooth v0.14.0

Used through a `replace` directive in the top-level `go.mod`.

Changes (all in `adapter_darwin.go`, marked "nelko-print patch"):

1. The CoreBluetooth managers are created in `Enable()` instead of when the
   package loads. Creating them makes macOS check Bluetooth access, and it
   kills a process whose launching app has no Bluetooth usage description
   (Terminal, test runners), even when Bluetooth is never used. This is what
   lets `nelko-print` run from the command line.
2. After the 10 s timeout in `Enable()`, it can be called again (upstream
   refused with "already calling Enable function").

Removed: `examples/`, tests, and the Nordic SoftDevice header folders
(`s1xx_nrf5x_*`), which are only used when building for microcontrollers.
License: see LICENSE (BSD-3-Clause), unchanged.
