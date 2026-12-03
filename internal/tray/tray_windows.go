//go:build windows

package tray

import (
	"bytes"
	"context"
	"encoding/binary"
	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"image"
	"image/color"
	"image/png"
	"time"
)

func Open(target string) error {
	op, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, op, path, nil, nil, windows.SW_SHOWNORMAL)
}

func run(ctx context.Context, a Actions) {
	systray.Run(func() {
		systray.SetIcon(icon())
		systray.SetTooltip("DocSync — local documentation")
		status := systray.AddMenuItem("Starting…", "")
		status.Disable()
		dashboard := systray.AddMenuItem("Open dashboard", "")
		syncNow := systray.AddMenuItem("Synchronize configured collections", "")
		pause := systray.AddMenuItem("Pause scheduling", "")
		systray.AddSeparator()
		repository := systray.AddMenuItem("Open Markdown repository", "")
		logs := systray.AddMenuItem("Open logs", "")
		quit := systray.AddMenuItem("Quit", "")
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			var paused bool
			update := func() {
				s, err := a.Status()
				if err != nil {
					a.Report(err)
					return
				}
				paused = s.Paused
				state := "Browser unavailable"
				if s.BrowserConnected {
					state = "Browser connected"
				}
				if paused {
					state += " · paused"
					pause.SetTitle("Resume scheduling")
				} else {
					pause.SetTitle("Pause scheduling")
				}
				status.SetTitle(state)
			}
			update()
			for {
				select {
				case <-ctx.Done():
					systray.Quit()
					return
				case <-ticker.C:
					update()
				case <-dashboard.ClickedCh:
					a.Report(a.Dashboard())
				case <-syncNow.ClickedCh:
					a.Report(a.Sync())
					update()
				case <-pause.ClickedCh:
					a.Report(a.Pause(!paused))
					update()
				case <-repository.ClickedCh:
					a.Report(a.Repository())
				case <-logs.ClickedCh:
					a.Report(a.Logs())
				case <-quit.ClickedCh:
					a.Quit()
					systray.Quit()
					return
				}
			}
		}()
	}, func() { a.Quit() })
}

// Tiny generated application icon; no downloaded branding or external assets.
func icon() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			c := color.NRGBA{R: 35, G: 57, B: 72, A: 255}
			if x >= 8 && x <= 23 && y >= 5 && y <= 26 {
				c = color.NRGBA{R: 232, G: 240, B: 244, A: 255}
			}
			if x >= 11 && x <= 20 && (y == 11 || y == 15 || y == 19) {
				c = color.NRGBA{R: 35, G: 57, B: 72, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var pngData bytes.Buffer
	_ = png.Encode(&pngData, img)
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, [3]uint16{0, 1, 1})
	ico.Write([]byte{32, 32, 0, 0})
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(pngData.Len()))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(22))
	ico.Write(pngData.Bytes())
	return ico.Bytes()
}
