![Media Cluster: your own PCs compress your videos and write the subtitles](images/cover.svg)

# Media Cluster

Turn the computers you already own into one machine for video work. Add a folder once, and every PC with a suitable GPU takes files from a shared queue: it compresses the video, writes the subtitles, or both. Everything runs on your own network. Nothing is uploaded to a cloud.

[Русская версия](README.ru.md)

![Queue: video compression and speech to text side by side](images/queue.jpg)

## Features

### Video compression
- Hardware encoding through `ffmpeg`: **NVIDIA NVENC** or **AMD AMF**, to **HEVC** or **H.264**.
- Ready-made profiles, or your own: quality level, encoder preset, resolution limit, audio handling.
- **20-second trial**: see the real size and quality before you start a big batch.
- Every result is checked after encoding.
- **Originals are never changed or moved.** The compressed copy appears next to them.

### Speech to text and subtitles
- Creates `.srt` subtitles for any video or audio file, for one file or a whole folder.
- Powered by [Tachyscribe](https://github.com/dd777mine/tachyscribe). One button downloads the engine and models; after that it works offline.
- English, Russian and Ukrainian, detected automatically.
- **Built-in viewer**: video player, text by phrase with timestamps, click to jump, follow the spoken word, search, export to TXT, SRT, VTT or JSON.
- Can use your own speech recognition server instead.

![Built-in viewer: play the video, search the text, export subtitles](images/speech-to-text.jpg)

### Several computers, one queue
- One PC is the main one and holds the queue. The others join it and help.
- **No addresses to type** on a home network: the new PC finds the main one, you compare a code and click Allow.
- Invitation links for one hour, a day, a week or forever, revocable at any time.
- If the main PC goes offline, each computer finishes its own files and reports back later.
- Join or leave a cluster at any moment from the settings.

### Everyday comfort
- **Watched folders**: new files are picked up automatically.
- Progress, FPS, speed, size before and after, time remaining.
- Pause, reorder, retry.
- Interface in English, Russian and Ukrainian.

## Requirements

| | |
|---|---|
| System | Windows 10/11 with tray icon and window. Linux: no tray, control from a browser or the command line. |
| Tools | `ffmpeg` and `ffprobe` installed, or placed next to the program. |
| Video compression | A GPU with hardware encoding. A PC without one can still add its own files and receive the results. |
| Built-in speech to text | Windows and an NVIDIA GPU with about 1.8 GB of free video memory. |

## Getting started

1. Download `media-cluster.exe` from [Releases](https://github.com/dd777mine/media-cluster/releases/latest). The file is not signed, so Windows SmartScreen may warn you: **More info → Run anyway**. Or build it yourself:
   ```powershell
   go build -trimpath -ldflags "-s -w -H windowsgui" -o media-cluster.exe ./cmd/media-cluster
   ```
2. Run `media-cluster.exe`. On the first PC choose **Make this PC the main one**.
3. On every other PC pick the one that was found and click **Connect**.
4. Add files or a folder, then choose video, subtitles, or both.

## Security

Port 8095 is meant for your home network or a VPN. Do not forward it to the internet.

## Status

Early version. Expect rough edges, and please report them.

## License

[GPL-3.0](LICENSE). The speech engine is downloaded from [Tachyscribe](https://github.com/dd777mine/tachyscribe), which is GPL-3.0 too.
