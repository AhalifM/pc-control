# PhonePad

Control a Windows PC from a phone on the same Wi-Fi. The PC runs `PhonePad.exe`; the phone only needs its browser.

## Start

1. Run `PhonePad.exe`. The first time, Windows SmartScreen may say the publisher is unknown (the file isn't signed): choose **More info**, then **Run anyway**.
2. When Windows Firewall asks, choose **Allow**.
3. Scan the QR code with the phone's camera.
4. Add the page to the phone's home screen. From then on it opens already paired.

PhonePad sits in the system tray. Right-click the icon to show the code again, start it with Windows, or quit.

## Trackpad

| Gesture | Does |
| --- | --- |
| Slide / tap | Move / click |
| Tap, then hold and slide | Drag |
| Two-finger tap / slide / pinch | Right-click / scroll / zoom |
| Three-finger tap | Middle click |
| Three fingers sideways / up / down | Switch apps / all windows / desktop |
| Four fingers sideways | Switch desktops |

The strip on the right scrolls with one finger. Ctrl, Shift, Alt and Win apply to the next key or click; tap twice to lock them.

## Good to know

- **Programs running as administrator** ignore PhonePad unless PhonePad is also run as administrator. The Windows lock screen and admin prompts can't be controlled.
- **Security:** only paired phones on your network can connect, but traffic isn't encrypted. Use it on Wi-Fi you trust, and don't type passwords through it on shared networks.
- **If the PC's address changes**, scan the code again. Reserving an address for the PC in the router avoids this, or pick the PC name under the QR code.

## Build

With Go installed, run `./build.sh` (any OS) to make `dist/PhonePad.exe`, and `go test ./...` for the tests. The phone page is `web/remote.html`; shortcuts are the `SHORTCUTS` list in it.
