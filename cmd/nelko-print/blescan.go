package main

import (
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// bleScanDuration is how long one Bluetooth LE scan listens for printers.
const bleScanDuration = 5 * time.Second

// tapSelect is a Select that also reports taps, so tapping the empty BLE
// printer dropdown can start a scan.
type tapSelect struct {
	widget.Select
	onTap func()
}

func newTapSelect(onTap func()) *tapSelect {
	s := &tapSelect{onTap: onTap}
	s.OnChanged = func(string) {}
	s.ExtendBaseWidget(s)
	return s
}

func (s *tapSelect) Tapped(e *fyne.PointEvent) {
	if s.onTap != nil && !s.Disabled() {
		s.onTap()
	}
	s.Select.Tapped(e)
}

// scanRing draws a circular progress ring, laid over the scan button so it
// circles the search icon. It is rendered per device pixel, so it stays
// sharp on Retina screens, and does not take taps (they reach the button).
type scanRing struct {
	raster *canvas.Raster
	mu     sync.Mutex
	value  float64 // 0..1
}

func newScanRing() *scanRing {
	r := &scanRing{}
	r.raster = canvas.NewRaster(r.draw)
	r.raster.Hide()
	return r
}

// SetValue sets the progress and redraws. Like show and hide, it is meant
// for the scan's goroutines and hands the redraw to the main thread.
func (r *scanRing) SetValue(v float64) {
	r.mu.Lock()
	r.value = v
	r.mu.Unlock()
	fyne.Do(r.raster.Refresh)
}

func (r *scanRing) show() { fyne.Do(r.raster.Show) }
func (r *scanRing) hide() { fyne.Do(r.raster.Hide) }

// draw renders a faint full circle (the track) and, on top, an arc that
// starts at 12 o'clock and runs clockwise for the current progress.
func (r *scanRing) draw(w, h int) image.Image {
	r.mu.Lock()
	value := r.value
	r.mu.Unlock()

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	size := math.Min(float64(w), float64(h))
	thick := math.Max(2, size*0.07)
	outer := size/2 - thick*0.5 - size*0.08 // a little inside the button edge
	inner := outer - thick
	cx, cy := float64(w)/2, float64(h)/2
	sweep := value * 2 * math.Pi

	prog := toNRGBA(theme.Color(theme.ColorNamePrimary))
	track := toNRGBA(theme.Color(theme.ColorNameDisabled))
	track.A /= 3

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			// Anti-aliased coverage of the ring band at this pixel.
			cov := math.Min(d-inner+0.5, outer-d+0.5)
			if cov <= 0 {
				continue
			}
			cov = math.Min(cov, 1)
			// Angle from 12 o'clock, clockwise, in [0, 2π).
			ang := math.Atan2(dx, -dy)
			if ang < 0 {
				ang += 2 * math.Pi
			}
			c := track
			if ang <= sweep {
				c = prog
			}
			c.A = uint8(float64(c.A) * cov)
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func toNRGBA(c color.Color) color.NRGBA {
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

const (
	// bleScanExpected is the usual wall time of a scan: the listening time
	// plus starting and stopping the adapter.
	bleScanExpected = bleScanDuration + time.Second
	// ringLinearUntil is the fraction filled linearly; the rest eases out.
	ringLinearUntil = 0.8
	ringFrame       = 16 * time.Millisecond // ~60 fps
	ringFinish      = 200 * time.Millisecond
)

// scanProgressAt maps elapsed time to ring progress. It fills linearly up to
// ringLinearUntil at the expected rate, then eases out exponentially toward
// (but never reaching) a full circle, so a scan that runs long keeps moving
// slowly instead of stopping. The ease-out starts at the same speed as the
// linear part, so there is no visible kink.
func scanProgressAt(elapsed time.Duration) float64 {
	t := elapsed.Seconds() / bleScanExpected.Seconds() // 1.0 = expected end
	if t <= ringLinearUntil {
		return t
	}
	rest := 1 - ringLinearUntil
	return ringLinearUntil + rest*(1-math.Exp(-(t-ringLinearUntil)/rest))
}

// showScanProgress shows the ring around the search icon and animates it
// while the scan runs. Call the returned function when the scan ends: the
// ring then sweeps quickly to full before it disappears. Call both from the
// scan's goroutine: done blocks until the ring is gone.
func (a *App) showScanProgress() (done func()) {
	a.bleScanRing.SetValue(0)
	a.bleScanRing.show()

	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		start := time.Now()
		t := time.NewTicker(ringFrame)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				a.bleScanRing.SetValue(scanProgressAt(time.Since(start)))
			}
		}
	}()

	return func() {
		close(stop)
		<-finished
		// Sweep the remaining arc to a full circle, then hide.
		a.bleScanRing.mu.Lock()
		from := a.bleScanRing.value
		a.bleScanRing.mu.Unlock()
		start := time.Now()
		for el := time.Duration(0); el < ringFinish; el = time.Since(start) {
			f := float64(el) / float64(ringFinish)
			a.bleScanRing.SetValue(from + (1-from)*(1-(1-f)*(1-f))) // ease-out
			time.Sleep(ringFrame)
		}
		a.bleScanRing.SetValue(1)
		time.Sleep(ringFrame * 4)
		a.bleScanRing.hide()
	}
}
