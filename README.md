# boardlog

A flight recorder for Arduino, ESP32, STM32 and anything else that prints to a serial port. Plug the board in. boardlog finds the port and the speed, records everything, and draws the numbers as a graph.

![The boardlog window: four graphs of a motor test, with an earlier run in grey behind them, and the board's text on the right](docs/screenshot.png)

[Türkçe](#türkçe)

## What it does

- **Finds the speed by itself.** No more guessing between 9600 and 115200. It listens at each speed until the bytes turn into text.
- **Always records.** You don't press anything first. Every run is a plain text file in your `boardlog` folder.
- **Compares two runs.** Change a value in your code, run again, and see the new curve on top of the old one.
- **Explains crashes.** When the board prints `Brownout detector was triggered`, you read "The supply voltage dropped too low. Try a shorter cable or a stronger power supply." It knows the common ESP32 and ESP8266 messages and a few general ones.
- **Survives resets and pulled cables.** It connects again and continues the same run.
- **Reads the print format you already have:** `temp:23.5 hum:40`, `temp=23.5, hum=40`, `23.5,40` (with or without a header line), JSON, and Teleplot's `>temp:23.5`.

There is a window and a terminal version. The window is in English and Turkish.

## Install

**Windows:** download the zip from [Releases](https://github.com/bdurrahman/boardlog/releases), unpack it and open `boardlog.exe`. There is nothing to install. Windows may say it does not know the program, because it is not signed: choose **More info**, then **Run anyway**.

**Linux, or from source:** you need [Go](https://go.dev/dl/) 1.26 or newer.

```
git clone https://github.com/bdurrahman/boardlog
cd boardlog
go build
./boardlog
```

On Linux your user must be allowed to open serial ports (`sudo usermod -aG dialout $USER`, then log in again).

No board at hand? Press **Try a pretend board**.

## Uploading while boardlog is open

A serial port belongs to one program at a time. Press **Free the port**, upload your code, then press **Take the port back**.

## In the terminal

On Windows the terminal version is `boardlog-cli.exe`.

```
boardlog watch              record; type a line to send it to the board
boardlog ports              list the serial ports
boardlog runs               list the recorded runs
boardlog csv 1 > run.csv    save the newest run as CSV
boardlog compare 1 2        compare the numbers of two runs
```

`compare` prints this:

```
The first 25.9 s, the length of the shorter run.

A  2026-12-22_14-12-32 kp 2.5.log
B  2026-12-22_14-02-32 kp 1.log

                        A average    B average    change   A lowest..highest      B lowest..highest
target                     1246.2       1245.1     -0.1%   900..1800              900..1800
rpm                        1234.2       1212.3     -1.8%   131.8..1813.5          45.5..1817.2
current                    0.5556      0.54399     -2.1%   -4.42..5.07            -1.7..2.75
temp                       28.525       28.257     -0.9%   24..31.5               24.1..30.9
```

## What it can't do

- It reads text. Binary protocols are not decoded.
- It tries the 17 common speeds. For any other speed, type it with `--baud`.
- The speed search needs about 24 readable characters. A board that prints one short line a minute takes a while. You can set the speed yourself under **Port and speed**.
- The window draws the last 300,000 lines of a live run. The file keeps all of them.

## How it was tested

The speed search is tested on a simulated wire: text is turned into bits at one speed and sampled at another, for every pair of the 17 speeds it knows, including text with Turkish letters. Recording, reconnecting and freeing the port were tested with a virtual serial port on Linux, and with the Windows program under Wine. **It has not been tried on a real board yet.** If yours does not work, please [open an issue](https://github.com/bdurrahman/boardlog/issues) with the name of the board and what `boardlog ports` prints.

## The code

- `detect.go` finds the port and the speed
- `parse.go` finds the numbers in a line
- `events.go` holds the crash messages. Adding one takes one line.
- `recorder.go` keeps the connection and writes the file
- `runs.go` reads files, makes CSV
- `server.go` and `web/` are the window. It is a page that only this computer can open.
- `boardlog_test.go` holds the tests: `go test`

Written with Claude (Anthropic). MIT license. Uses [go.bug.st/serial](https://github.com/bugst/go-serial) (BSD), the fonts Barlow and Overpass Mono (OFL).

## Türkçe

Arduino, ESP32, STM32 ve seri porta yazan her kart için kara kutu. Kartı tak: port ve hızı kendisi bulur, gelen her şeyi kaydeder, sayıların grafiğini çizer. İki kaydı üst üste koyup karşılaştırabilirsin. Kart çökerse nedenini sade bir dille yazar.

**Windows:** [Releases](https://github.com/bdurrahman/boardlog/releases) sayfasından zip dosyasını indir, klasöre çıkar, `boardlog.exe` dosyasını aç. Kurulum yok. Windows programı tanımadığını söylerse **Ek bilgi**, sonra **Yine de çalıştır** de. Kartın yoksa **Sahte kartla dene** düğmesine bas.

Kod yüklerken **Portu bırak** düğmesine bas, yükleme bitince **Portu geri al** de.
