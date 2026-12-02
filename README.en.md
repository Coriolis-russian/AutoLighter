# AutoLighter

[Русский](README.md)

AutoLighter switches between light and dark themes on Windows 10 and 11 x64 using the light near your webcam. Open the tray menu to see the latest reading and set how dim or bright it should get before Windows changes theme.

| Light theme at 47% | Dark theme at the same 47% |
| :---: | :---: |
| <img src="docs/screenshots/en/light.png" width="368" alt="At 47%, between the 38% and 50% handles, automatic mode keeps the light theme"> | <img src="docs/screenshots/en/dark.png" width="368" alt="With the same handles and reading, automatic mode keeps the dark theme"> |

## Getting started

1. Download the Windows x64 ZIP, extract it to a folder you can write to and run `AutoLighter.exe`. [Download AutoLighter](https://github.com/Coriolis-russian/AutoLighter/releases/latest/download/AutoLighter-windows-x64.zip) · [Build from source](#build)
2. Click the sunrise icon near the clock or look in the hidden-icons menu. Select a camera under **Settings → Webcam**.
3. Drag the round handle to set the threshold. Drag the smaller handle to its left to adjust the tolerance, then turn on **Automatic mode**.

AutoLighter starts in manual mode on a fresh installation and remembers your choice on later launches. Opening the tray menu takes a webcam reading immediately and starts a 3-second sampling interval. Click the circular arrows beside the percentage for a fresh reading at any time.

Closing the menu restores the background interval from **Settings → Interval**. The default is 5 seconds. Other choices are 20 seconds, 1 minute and 5 minutes. Check **Start with Windows** to launch AutoLighter at sign-in. **Quit AutoLighter** at the bottom of the main menu stops sampling and removes the tray icon.

## Adjusting the brightness scale

The triangle above the scale shows the latest reading. The number rounds down, so 49.9% appears as 49%. The round handle sets the light-theme threshold from 5% to 100%. Drag the smaller handle to its left to set the width of the buffer. Only the track between the two handles is highlighted. The buffer is at least 5 percentage points wide. If you move the left handle to 0%, even a zero reading falls inside the buffer.

The default threshold is 50% and the tolerance is 5 percentage points.

- As the room gets darker, the light theme stays on down to and including 45%. A reading below 45% switches Windows to dark.
- As the room gets brighter, the dark theme stays on until the reading reaches 50%. At 50% or above, Windows switches back to light.

Release the mouse to save a change or press **Esc** to cancel the drag. With the keyboard, use **Tab** to select **Threshold** or **Tolerance**, then **←** and **→** to move that handle one percentage point at a time.

The sun or moon beside **Automatic mode** shows which theme AutoLighter would choose, even in manual mode. The **Windows theme** switch changes the app and system themes together in manual mode and displays the current app theme in automatic mode. If the camera disconnects, automatic switching waits for a fresh reading.

## Dark theme at shutdown

Leave AutoLighter running in the tray with **Automatic mode** on. When you shut down or restart the PC, it sets both the app and system themes to dark, even with the webcam unplugged. Windows uses that theme for your desktop at the next sign-in. Once AutoLighter starts again, a reading at or above your threshold switches it back to light.

AutoLighter waits for Windows to confirm shutdown before saving the theme. Cancelling shutdown, signing out or choosing **Quit AutoLighter** keeps your current theme. Manual mode also keeps your choice through shutdown and restart.

At startup, AutoLighter requests shutdown priority `0x3FF`, the highest available to a regular Windows app. System processes and other apps with the same priority can receive the notification earlier. [Windows process shutdown order](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-setprocessshutdownparameters)

## Language and portable settings

Choose **Use Windows language**, **English** or **Русский** under **Settings → Language**. By default, AutoLighter uses the Windows display language. For example, `ru-RU` can use `locales\ru.ini`. A missing translation falls back to English. Selecting a language updates the open menu immediately.

On first launch, AutoLighter creates `settings.ini` beside the executable. It stores the language, camera, sampling interval, mode, threshold and tolerance. The threshold and tolerance apply to all cameras. Translations live in the adjacent `locales` folder. These files use UTF-8 text with one `key=value` per line. Copy the whole folder to move your preferences to another computer. Windows stores the executable path for startup. If you move the app, enable startup from the new location.

AutoLighter reads the threshold (`threshold`) and the width of the buffer to its left (`tolerance`) from `settings.ini`. If you set a webcam threshold of 50% or less in version 0.2.0, double both values to keep switching themes at the same light levels.

If the portable INI is missing, AutoLighter imports the old `%LOCALAPPDATA%\AutoLighter\settings.json` once. It keeps the mode, camera and interval. It takes the lowest of the selected camera’s last three bright marks and converts it to the new scale if it came from a webcam frame. It rounds the result to a whole percentage and limits it to 5–100%. With no suitable marks, the starting threshold is 50%.

<details>
<summary>Settings menus</summary>

| Settings | Language |
| :---: | :---: |
| <img src="docs/screenshots/en/settings.png" width="368" alt="Camera, interval, language and startup settings"> | <img src="docs/screenshots/en/language.png" width="368" alt="Use Windows language selected, with English as the current language"> |

| Webcam | Interval |
| :---: | :---: |
| <img src="docs/screenshots/en/cameras.png" width="368" alt="Check mark beside the selected Logitech C270 webcam"> | <img src="docs/screenshots/en/intervals.png" width="368" alt="20-second sampling interval selected"> |

</details>

## How light is measured

In the background, AutoLighter requests a reading in lux if Windows associates an ambient light sensor with the selected camera. It maps lux to a logarithmic scale from 0 to 100%, with 100,000 lux at the top.

While the menu is open, or if the sensor is unavailable, AutoLighter measures the average brightness of a webcam frame. The scale reaches 100% when the frame is half as bright, on average, as a fully white frame. A frame that read 47% in version 0.2.0 now reads about 94%.

Auto exposure can hide a change in room lighting. When you turn on a lamp, for example, the picture brightens briefly and the camera dims it again.

When Windows confirms that AutoLighter is the only app streaming from the camera, it saves the current settings. It sets the exposure to 1/64 second and gain to 0, turns off backlight compensation and waits for a fresh frame. It restores the previous settings after the sample, including when a sample is cancelled. If the driver fails to confirm the restore, the tray menu reports the error.

When another app is streaming from the camera, or Windows cannot identify who is using it, AutoLighter only reads the controls. The driver must confirm the 1/64-second exposure, zero gain and disabled backlight compensation before and after the frame. If any setting differs or cannot be read, AutoLighter skips the sample and keeps the current Windows theme. With auto exposure on, the menu shows “Skipped: auto exposure is on”. [How Windows reports camera activity](https://learn.microsoft.com/en-us/windows/win32/api/mfidl/nn-mfidl-imfsensoractivitymonitor)

Frames stay in memory. AutoLighter requests up to 160 pixels on the longer side when the driver supports resizing. The camera light may turn on during a sample. If Windows blocks access, allow desktop apps to use the camera in Windows privacy settings. If your readings change after upgrading from version 0.1, turn on your usual lighting, click the refresh arrows and adjust the threshold.

## Build

With Go 1.25 or newer on your `PATH`, open PowerShell in the project directory and run

```powershell
.\scripts\build.ps1
```

The script builds `bin\AutoLighter.exe` with its tray icon, copies the translations to `bin\locales` and packages both in `bin\AutoLighter-windows-x64.zip`. GDI+ draws the icons and switches. Windows draws the text at the pixel density of the monitor. Camera sampling and Windows theme changes run on separate background workers. If you replace `assets/autolighter.ico`, run `go generate ./cmd/autolighter` before building to update the embedded icon.

| Directory | Contents |
| --- | --- |
| [cmd/autolighter](cmd/autolighter/) | Application entry point and Windows icon resource |
| [internal](internal/) | Application control, camera access, brightness scale, translations, settings, tray UI and Windows theme support |
| [assets](assets/) | SVG and ICO versions of the icon |
| [scripts](scripts/) | Build and screenshot scripts |
| [docs/screenshots](docs/screenshots/) | Menu screenshots used by both READMEs |

## Tests

Go tests live alongside the code in `*_test.go` files. The default Windows suite runs without a webcam. The theme and startup tests use a temporary registry key. The shutdown test sends Windows session messages to its own tray window and checks the saved theme after both cancellation and confirmation.

```powershell
go test ./...
go vet ./...
```

To test a webcam, enable auto exposure and close other apps that are streaming from it. The test compares camera settings before and after an idle sample, then opens a video stream in a second process. It checks that AutoLighter skips the auto-exposed frame, the other process continues to receive video, and sampling resumes after that process exits. If you have multiple cameras, set `AUTOLIGHTER_TEST_CAMERA_NAME` to the exact name, for example `Logi C270 HD WebCam`.

```powershell
$env:AUTOLIGHTER_TEST_CAMERA = '1'
go test -count=1 -run '^TestPhysicalCamera$' -v ./internal/camera
Remove-Item Env:\AUTOLIGHTER_TEST_CAMERA
```

On pushes and pull requests, GitHub Actions checks formatting and module files, runs `go vet` and the race-enabled tests, and builds the Windows executable. A Linux job tests brightness, switching thresholds, settings and translations with the minimum Go version from `go.mod`. [CI workflow](.github/workflows/ci.yml)

To refresh the README screenshots on Windows, run `.\scripts\screenshots.ps1`. It renders both languages with fixed sample readings using the same code that paints the tray menu.
