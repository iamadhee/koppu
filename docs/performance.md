# Performance

Measured on 16 December 2026 with version 0.1.

- **Server:** Intel i5-12500H, 14 GB RAM, NVMe disk, Ubuntu 26.04, Docker.
- **Client for the network tests:** a MacBook on Wi-Fi, through Tailscale.

## Against the targets

| Target | Result |
|---|---|
| First page: less than 100 KB of JavaScript | 41.5 KB |
| Open a folder with 10,000 files: less than 100 ms | 20 ms on the server, 35 ms through Wi-Fi |
| Smooth scroll with 100,000 files | 60 frames per second, 29 rows in the page |
| Search in 1 million names: less than 50 ms | 0.8 to 3.4 ms |
| Download: 95% of the network speed or more | 102% (11.8 MB/s, plain TCP 11.5 MB/s) |
| Upload: 95% of the network speed or more | 99% (14.9 MB/s, plain TCP 15.1 MB/s) |
| Memory without load: less than 50 MB | 10 MB with 10,000 files, 42 MB immediately after a 1 GB upload |

A real Chrome on the server uploaded a 7.6 GB film at 424 MB/s, without a network.

Wi-Fi speed changes all the time, so a difference of some percent has no meaning.

## Films

Measured with version 0.2 and one film: 4K, HEVC 10 bit, 2 h 38 min, 7.6 GB, MKV. The time is from the click to the moving picture, through Wi-Fi.

| Way | Start | Jump |
|---|---|---|
| The browser plays the file (Chrome) | 0.8 s | 0.8 to 1.2 s |
| New container, the same picture (Chrome) | 0.9 s | 1.5 to 1.8 s |
| Conversion to 1080p (Firefox) | 2.2 s | 2.4 to 3.5 s |

| Work of the server | Time |
|---|---|
| Read the tracks of the film | 0.1 s |
| Make one preview picture | 0.2 to 0.3 s |
| Read all 8 subtitle tracks, one time for each film | 9 s |
| Convert 1 minute to 1080p, without a graphics card | 19 s |
| Memory for one conversion of this 4K film | 0.9 GB |

A film with 90 Mbit/s plays too. The player then keeps less of the film in memory.

## Against other apps

One computer, no network, the same files, the same `curl` commands. Each app had its default settings and no login.

| Test | Koppu 0.1 | FileBrowser Quantum 2.1.0 | nextExplorer 4.0.1 | Cloudreve 4.20.0 |
|---|---|---|---|---|
| List 10,000 files | 20 ms | 123 ms | 97 ms | not measured |
| Search in 10,000 names | 1.5 ms | 4.2 ms | not measured | not measured |
| Download a large file | 7.4 GB/s | 3.8 GB/s | not measured | not measured |
| Memory after the tests | 10 MB | 70 MB | 217 MB | 134 MB (no load) |
| Docker image | 160 MB, small: 18.6 MB | 139 MB | 390 MB | 1.3 GB |

Cloudreve keeps its files in its own database, so it cannot list the same folder without an import.

## Run the test

    go run ./bench -url http://SERVER:8080 -dir /Files/Uploads -list /Files/Many -get /Files/film.mkv
    go test ./internal/index ./internal/server -run xxx -bench .
