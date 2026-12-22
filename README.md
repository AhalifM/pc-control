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

The strip on the right scrolls with one finger; the phone page's settings can move it to the left or the middle. The phone ticks as you scroll; on an iPhone (iOS 18 or later) only while a finger is on the strip. Ctrl, Shift, Alt and Win apply to the next key or click; tap twice to lock them.

## Point

Tap **Point** under the trackpad to use the phone like a laser pointer: aim the top of the phone at the screen and the cursor follows, with nothing to hold. The pad becomes two big areas for left and right click; hold one and aim to drag. The strip still scrolls. The cursor waits while you are on another page. Tap **Pause**, along the bottom of the pad, to stop it, or hold it while you turn the phone back to a comfortable position. The phone's screen stays on while pointing. **Aiming speed** and **Aiming steadiness** are in the phone page's settings: more steadiness hides hand shake, less follows faster.

Phones only share their motion sensors with HTTPS pages, so the first time, PhonePad moves to its secure page and the phone warns that the certificate isn't from a known company: your PC made it. Accept it, then add that page to the home screen in place of the old one. Some phones ask again after a while.

## Several PCs

Tap the PC's name at the top of the phone page to choose which PC you control. The PC the phone is paired with is the main one: it passes everything on to the others over an encrypted connection, so it has to be on, and the phone needs no other pairing, icon or certificate warning.

To add one, run `PhonePad.exe` on it (the same version) and allow it in Windows Firewall. Then, on the phone, tap the PC's name, **Add a PC**, choose it and type the six-digit code it shows. Tap × twice to remove it.

Shortcuts, favourites, apps and sound outputs are each PC's own; the page's settings stay the same everywhere. **Unpair all phones** on the other PC also shuts out the main one. The main PC keeps the keys to the others in its settings file.

## Your shortcuts

The four buttons above the page names are yours to set up: tap **+ Add**, then choose an app to open on the PC, text to type wherever the cursor is, or keys to press. Hold a button to change it. They stay above the phone's keyboard while you type, and are saved on the PC, unencrypted, so don't put passwords in them.

## Sound output

**Media** has a **Sound output** button that shows where the PC's sound plays. Tap it to switch to any other output that is connected, such as a monitor or a Bluetooth speaker. Programs with an output of their own, set in the program or in Windows' volume mixer, stay where they are.

## Pages

- **Trackpad:** under the pad are Point, Keyboard (live typing with the phone's keyboard), Copy and Paste. Copy and Paste press Ctrl+C and Ctrl+V on the PC. Left and right buttons appear only when **Tap to click** is off.
- **Keys:** shortcuts, or a keyboard with arrows, modifiers and F-keys.
- **Apps:** favourites (apps and websites), every open window, and all installed apps. Tap a window to switch to it; tap its × twice to close it.
- **Media:** what's playing, a volume slider, and video and slideshow buttons. Song titles need Windows 10 version 1809 or later and an app that reports them.
- **More:** send text and links, share the clipboard, and power.

## Good to know

- **Programs running as administrator** ignore PhonePad unless PhonePad is also run as administrator. The Windows lock screen and admin prompts can't be controlled.
- **Security:** only paired phones on your network can connect, but traffic is only encrypted on the secure page (see Point). Otherwise, use it on Wi-Fi you trust, and don't type passwords through it on shared networks.
- **If the PC's address changes**, scan the code again. Reserving an address for the PC in the router avoids this, or pick the PC name under the QR code.

## Build

With Go installed, run `./build.sh` (any OS) to make `dist/PhonePad.exe`, and `go test ./...` for the tests. The phone page is `web/remote.html`, `.css` and `.js`; shortcuts are the `SHORTCUTS` list in `remote.js`. The Saira font is under the SIL Open Font License (`web/saira-LICENSE.txt`).
