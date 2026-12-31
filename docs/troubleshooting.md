# Troubleshooting

Back to the [README](../README.md).

The app and its crash watchdog log to `stillboard.log` in the log folder of the app. `stillboard run` logs to stderr.

## "stillboard is already running"

Only one stillboard drives the display at a time. A second start of the app only shows the window of the running app.
This message shows when another copy holds the display, for example `stillboard run`. Stop that copy:

- The app: use Quit in its tray menu or its window.
- `stillboard run`: press Ctrl-C in its terminal, or send it SIGTERM.

After a crash, the crash watchdog holds the lock for a short time. A new start of the app waits up to 60 s for it.

## The window shows a link message

Details in the window shows the error text. The log has it too.

| Message | Fix |
|---|---|
| "Bluetooth is off on this computer." | Turn it on. |
| "Bluetooth is blocked on this computer." | Turn on its switch, or run `rfkill unblock bluetooth`. |
| "This computer has no working Bluetooth adapter." | Connect one, or check its driver. |
| "stillboard may not use Bluetooth on this computer." | On macOS, allow it in System Settings, Privacy and Security, Bluetooth. Then start stillboard again. |
| "Waits for the panel to wake." | Nothing to do. |
| "The display does not answer." | Make sure that it is on, charged and near this computer. |
| "The Bluetooth link broke." | If this continues, turn Bluetooth off and on. |
| "The display link failed." | Close other programs that connect to the display. Read the error text in Details. |

The window is often closed. When the display is not found for 10 minutes, the app shows one desktop notification.
It closes when the display answers again. The next loss gives a new one.

A panel that sleeps is not found only after 2 sleeps and 1 minute with no advert, and not before 3 minutes.
See [A panel that sleeps](usage.md#a-panel-that-sleeps).

## The tray icon does not show

GNOME needs the AppIndicator extension to show the tray icon. Without it, use the Quit button in the window.

## The window does not open on Ubuntu 24.04

Ubuntu 24.04 blocks the WebKitGTK sandbox for a program without an AppArmor profile. The `.deb` installs that
profile. When the sandbox cannot start, the tarball and the AppImage show the fixes in a dialog and in the log.

## macOS or Windows blocks the app

The builds are not signed, so each system warns once. See the steps for [macOS](install.md#macos) and
[Windows](install.md#windows).

## A GitHub view shows a notice

The GitHub views need `gh` on your computer, logged in with `gh auth login`.

## The stock view shows no new prices

- Check that the app shows "Key set" in the Stocks tab.
- The free key allows 25 requests a day. stillboard stops at 25 until the next day in New York.
- The daily fetch asks for a US ticker (no exchange suffix) only after a new New York close (16:30 on a weekday).

## A hand edit of config.json has no effect

An invalid file is not used: stillboard keeps the last good settings and logs the error. An unknown field, or a field
on the wrong view, is an error. In a file of a higher version, from a newer stillboard, this build ignores the
fields it does not know, uses the default for a value that it refuses, and does not save the file.
See [Settings](config.md) for each field and its limits.

## The display keeps an old frame after a quit or a crash

- A quit or a crash while the panel sleeps sends no "stopped" line.
- A kill of the whole session or scope (for example by systemd-oomd) also stops the part that draws this line.

## The buttons do nothing

The buttons work when stillboard can see the display adverts. With one view on, the white buttons do nothing.
