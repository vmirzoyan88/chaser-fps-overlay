CHASER - an FPS overlay for any game or window

RUN IT
1. Unzip anywhere and double-click Chaser.exe.
2. Say Yes to the administrator prompt. Windows only shares frame timing with
   administrators.
3. F9 = simple view, F9 again = full view, F9 a third time = off.

UPDATING
Exit the old Chaser first (right-click the yellow C near the clock, Exit), then
replace Chaser.exe. Your settings carry over.

THE MENU (right-click the yellow C)
- Info in full view: tick what you want to see. The list stays open so you can
  tick several; click elsewhere to close it. "Standard layout" puts everything
  back, graphs included. Long panels split into columns.
- Graphs: tick any mix of frame time, FPS, frame time spread, GPU and CPU load,
  GPU temperature, GPU power, VRAM, RAM and network. Choose filled, line or bars,
  and the last 12, 30 or 60 seconds.
- Graph in simple view: which graph the small panel shows.
- Record: measures one app from start to stop, up to 30 minutes, and saves a
  picture report and a spreadsheet file (.csv) in Documents, Chaser recordings.
  Ctrl+F10 starts and stops it. It works with the panel hidden.
- Hotkey, Position (with Free move), Size, Opacity, Theme.

GOOD TO KNOW
- Use borderless or windowed mode. Old-style exclusive fullscreen hides every
  normal window, this one included.
- It measures whichever window you last clicked. A recording stays on the app it
  started with.
- While Chaser runs it takes its hotkeys, so other programs will not see them.
- A dash means the reading is not available. GPU temperature, power, clocks, fan
  and slowdown reason need an NVIDIA card, and many laptops report no fan speed.
- CPU temperature is not included: reading it needs a kernel driver, which some
  anti-cheat systems object to.
- "real FPS" appears with frame generation in games that send NVIDIA Reflex
  markers. Driver-level frame generation cannot be detected.
- It does not inject into games or read their memory. Even so, no overlay can
  promise how every anti-cheat will react.
- Settings are saved in %APPDATA%\Chaser\config.json.

Source code, licenses and updates:
https://github.com/vmirzoyan88/chaser-fps-overlay
Font licenses are in the licenses folder.
