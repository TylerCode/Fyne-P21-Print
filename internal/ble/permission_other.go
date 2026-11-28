//go:build !darwin

package ble

// Only macOS has a per-app Bluetooth permission.
func bleAuthorization() BLEPermission { return BLEPermissionAllowed }

func requestPrompt() {}

// AskBLEPermissionAgain is a no-op: only macOS has a Bluetooth permission.
func AskBLEPermissionAgain() error { return nil }

// BLEPrivacySettingsURL is empty: only macOS has a Bluetooth permission.
const BLEPrivacySettingsURL = ""
