//go:build !darwin

package printer

// Only macOS has a per-app Bluetooth permission.
func bleAuthorization() BLEPermission { return BLEPermissionAllowed }

// AskBLEPermissionAgain is a no-op: only macOS has a Bluetooth permission.
func AskBLEPermissionAgain() error { return nil }

// BLEPrivacySettingsURL is empty: only macOS has a Bluetooth permission.
const BLEPrivacySettingsURL = ""
