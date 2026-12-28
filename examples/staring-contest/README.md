# Don’t Blink!

[Play online](https://staring-contest.millsmess.dev/) with a camera, microphone and a browser that supports WebRTC and video frame callbacks. Use two devices in the same region to try a round. Use headphones to prevent feedback.

1. Select the United States or Europe and choose **Join game**. The first player wakes the regional Engine. Leave the tab open during startup.
2. Allow the camera and microphone on the room screen. One person should be visible. The room is public. You can share its link while the other seat is free.
3. Blink exactly three times. Either eye counts. Overlapping closures count once. Reopen your eyes after each blink and close them again within 750 ms. Hold them open for more than 750 ms after the third blink. A fourth blink inside that window resets verification.
4. The timer starts once both players are verified with open eyes. The first player to blink, lose tracking, show another face or move too far away loses. Simultaneous losses on the same tick draw. A disconnect awards the remaining player a win and starts a fresh search in their region.

The microphone can be muted. Leaving stops capture. No TURN server, recording, history database or upload path is configured. The other player can see and hear you.

## Run locally

Complete the [repository setup](../../README.md#setup) and [select stock or local service images](../../README.md#play-star-skiff). The [Compose project](compose.yaml) builds only the [game image](Dockerfile). Run from the repository root.

```sh
dispat run build --package staring-contest --since all
dispat run stare-up --package staring-contest --since all
dispat run stare-smoke --package staring-contest --since all
dispat run play --package staring-contest --since all
```

Open [the Vite app](http://127.0.0.1:5174/) in two windows. Vite proxies regional WebSockets to ports 8180 and 8181 and Inspector to port 8182. The local Engines each need one distinct port on the same machine, 42000 and 42001, over TCP and UDP. Each Engine has its own private Redis container. Each region runs its own Inspector. The two regions share a signing key and Kafka. In Google Cloud, Redis starts and stops with its regional Engine VM. Stop Vite and run `dispat run stare-down --package staring-contest --since all` when done.

The first build downloads a checksum-pinned MediaPipe Face Landmarker model. [assets.ts](assets.ts) copies it and the packaged vision runtime to the game's origin. Rebuild the checked-in prediction module after changing [vision.go](vision.go) with `dispat run blink --package staring-contest --since all`.

## Protocol

The page at `/` sends a guest token to the selected Socket. The room URL uses a single region-qualified identifier such as `/01ABCDEFGH` (`00` for US, `01` for Europe). Inspector's opt-in `matchPairs` profile pairs public two-player CreateRoom calls under the lobby lock. It starts the session for the first caller and reserves the second seat for the next. Both use JoinRoom and Attach. A completed pair stays closed to replacements.

Socket carries admission, attachment and WebRTC signaling as JSON text tuples. `v1:media.description` carries an SDP object and `v1:media.candidates` carries a named list of ICE candidates. All gameplay travels directly between the browser and Engine over WebRTC. Engine relays VP8 and Opus through Pion. The publisher opens an unordered `input` channel with zero retransmissions. Each binary sample has eight bytes in network order.

| Bytes | Meaning |
| --- | --- |
| 0–3 | Increasing unsigned sample sequence |
| 4–5 | Right eye width and height |
| 6–7 | Left eye width and height |

The browser detects up to two faces and sends four distances, each rounded to units of 1/1024 of the frame width and capped at 255. Zero widths mark no face. A zero right width and nonzero left width mark multiple faces. Either width below 42 is too far. A lid is closed at or below 16% of its own eye width. The server counts closures separately for each eye.

The publisher also opens a reliable ordered `state` channel. On open, after reconnect or on an invalid patch the browser sends one byte, `0xff`. Engine replies to that browser with `0xff` followed by all seven view bytes. Other messages contain only changed (index, value) byte pairs in ascending index order. Clearing a field sends zero. An unchanged view sends nothing.

| View index | Meaning |
| --- | --- |
| 0, 1 | Seat verification progress in bits 0–3, present in bit 4, camera in bit 5. Zero means absent. |
| 2 | Waiting (0), running (1), blink (2), tracking lost (3), too far (4), multiple faces (5), draw (6) or opponent left (7). Bit 7 identifies a seat 1 win. |
| 3–6 | Final elapsed ticks, unsigned big-endian. The running clock is local. |

For example, seat 0 gaining a camera changes its byte from `0x10` to `0x30`. The entire application payload is `00 30`. No tick, timestamp, player ID or JSON wrapper travels with it.

Run `dispat run wasm --package staring-contest --since all` to rebuild [blink.wasm](public/blink.wasm) with [TinyGo](../../clients/wasm/README.md). The TypeScript client loads `classify` and `predict` through `loadGameWasm`.

The same Go rules run in a standalone WebAssembly module and the 60 Hz session. The browser predicts each frame and matches confirmed blink transitions against recent local predictions, preserving newer observations. Engine uses the newest sequenced sample per tick. Verification allows 45 ticks per closure and between blinks. More than 15 ticks without fresh input counts as tracking loss. This sample trusts browser measurements. It cannot detect a client that fabricates eye data.

See [the regional deployment](../../infra/README.md) for startup, costs and release commands.
