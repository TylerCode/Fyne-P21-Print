package main

import "testing"

// The Image tab's threshold and invert apply to images only; the other tabs
// print pure black and white with their own Invert.
func TestMonoSettingsOnlyForImageTab(t *testing.T) {
	a := &App{threshold: 40, invert: true}
	for _, tab := range []string{"Designer", "Text", "Cable"} {
		a.activeTab = tab
		if th, inv := a.monoSettings(); th != 128 || inv {
			t.Errorf("%s tab: threshold %d invert %v, want 128 false", tab, th, inv)
		}
	}
	a.activeTab = "Image"
	if th, inv := a.monoSettings(); th != 40 || !inv {
		t.Errorf("Image tab: threshold %d invert %v, want 40 true", th, inv)
	}
}
