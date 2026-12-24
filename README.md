# Chaser

A clean FPS overlay for any Windows game or window. One key cycles through a simple view, a full view and off.

<p>
  <img src="docs/simple.png" width="400" alt="Simple view with FPS, resolution, frame time and a graph">
  <img src="docs/full.png" width="330" alt="Full view with lows, limits, GPU, CPU, RAM and VRAM">
</p>

*Pictures use sample readings.*

## What it does

- **One key, three states.** F9 shows the simple view, F9 again shows the full view, and a third press hides it.
- **Tells you what is limiting you** in plain words, such as "GPU is the limit".
- **Shows real FPS next to generated FPS** when a game uses frame generation and sends NVIDIA Reflex markers.
- **24 readings you can switch on or off:** lows, averages, loads, clocks, temperature, power, fan, RAM, VRAM, network, disk, battery, every CPU core and more.
- **Nine graphs** in any mix, drawn filled, as a line or as bars.
- **Records benchmarks.** Ctrl+F10 starts and stops a run, then saves a picture report and a CSV file.
- **11 themes**, background opacity from 0 to 100%, and a panel you can drag anywhere.
- **One small file.** No installer and nothing running in the background after you exit.

![Everything switched on](docs/everything.png)

![A saved recording report](docs/report.png)

![All themes](docs/themes.png)

## Get started

1. Download `Chaser.zip` from [Releases](../../releases/latest) and unzip it.
2. Run `Chaser.exe` and accept the administrator prompt.
3. Press **F9**.

Right-click the yellow **C** near the clock for every option.

**Why administrator?** Windows only shares frame timing with administrators.

**Why does Windows warn me?** The app is not code-signed, so SmartScreen does not recognize it. The download is built by GitHub from the code in this repository, and you can also build it yourself.

## Good to know

- Use borderless or windowed mode. Exclusive fullscreen hides every normal window, this one included.
- Chaser reads frame events from Windows' own tracing (ETW), the same source Intel PresentMon uses. It does not inject into games or read their memory. Even so, no overlay can promise how every anti-cheat will react.
- GPU temperature, power, clocks, fan and slowdown reason need an NVIDIA card. Other cards still get load and VRAM.
- There is no CPU temperature, because reading it needs a kernel driver.
- Frame generation done by the driver cannot be detected.
- While Chaser runs, it takes its hotkeys, so other programs will not see them. You can change them in the menu.
- It has mostly been tested on one NVIDIA laptop. Reports from AMD and Intel systems are very welcome.
- Settings are saved in `%APPDATA%\Chaser\config.json`, and recordings in `Documents\Chaser recordings`. Chaser sends nothing over the internet.

## Build it yourself

With [Go](https://go.dev/dl/) 1.24 or newer, and no other dependencies:

```
go test .
go build -trimpath -ldflags "-H windowsgui -s -w" -o Chaser.exe .
```

To publish a new version, change the number in `VERSION`. GitHub builds it and posts the release.

## Credits

The look is inspired by the F9 performance overlay in VODKA. Chaser is a separate project with its own code, and is not affiliated with or endorsed by VODKA.

Built with help from Claude.

Chaser is released under the [MIT License](LICENSE). It includes outlines from the Archivo Black and Roboto fonts, which stay under the SIL Open Font License. See [licenses](licenses).
