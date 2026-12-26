# Don’t Blink!

[Play online](https://staring-contest.millsmess.dev/) with a camera, microphone and a browser that supports WebRTC and video frame callbacks. Use two devices in the same region to try a round. Use headphones to prevent feedback.

1. Select the United States or Europe and choose **Join game**. The first player wakes the regional Engine. Leave the tab open during startup.
2. Allow the camera and microphone on the room screen. One person should be visible. The room is public. You can share its link while the other seat is free.
3. Blink exactly three times. Reopen your eyes after each blink and close them again within 250 ms. Hold them open for more than 250 ms after the third blink. A fourth blink inside that window resets verification.
4. The timer starts once both players are verified with open eyes. The first player to blink, lose tracking, show another face or move too far away loses. Simultaneous losses on the same tick draw. A disconnect awards the remaining player a win and starts a fresh search in their region.

The microphone can be muted. Leaving stops capture. No TURN server, recording, history database or upload path is configured. The other player can see and hear you.

## Run locally

After the [repository setup](../../README.md#setup), run these from the root with Docker available.

```sh
dispat run build --package inspector,socket,staring-contest --since all
dispat run stare-up --package staring-contest --since all
dispat run stare-smoke --package staring-contest --since all
dispat run play --package staring-contest --since all
```

Open [the Vite app](http://127.0.0.1:5174/) in two windows. Vite proxies the two regions to ports 8180 and 8181. The local Engines each need one distinct port on the same machine, 42000 and 42001, over TCP and UDP. Each Engine has its own private Redis container. The two regions share Inspector and Kafka. In Google Cloud, Redis starts and stops with its regional Engine VM. Stop Vite and run `dispat run stare-down --package staring-contest --since all` when done.

The first build downloads a checksum-pinned MediaPipe Face Landmarker model. [assets.ts](assets.ts) copies it and the packaged vision runtime to the game's origin. Rebuild the checked-in prediction module after changing [vision.go](vision.go) with `dispat run blink --package staring-contest --since all`.

## Protocol

The page at `/` sends a guest token to the selected Socket. The room URL uses a single region-qualified identifier such as `/eu-ABCDEFGH`. Inspector's opt-in `matchPairs` profile pairs public two-player CreateRoom calls under the lobby lock. It starts the session for the first caller and reserves the second seat for the next. Both use JoinRoom and Attach. A completed pair stays closed to replacements.

Socket carries WebRTCSignal and authoritative state. Engine relays VP8 and Opus through Pion. The publisher opens an unordered `input` channel with zero retransmissions. Each binary sample has eight bytes in network order.

| Bytes | Meaning |
| --- | --- |
| 0–3 | Increasing unsigned sample sequence |
| 4–5 | Left eye width and height |
| 6–7 | Right eye width and height |

The browser detects up to two faces and sends four distances, each rounded to units of 1/1024 of the frame width and capped at 255. Zero widths mark no face. A zero left width and nonzero right width mark multiple faces. Either width below 42 is too far. Both lids at or below 16% of their respective eye widths count as closed.

The same Go rules run in a standalone WebAssembly module and the 60 Hz session. The browser predicts each frame and replays unacknowledged observations over the latest server state. Engine uses the newest sequenced sample per tick. Verification allows 15 ticks per closure and between blinks. More than 15 ticks without fresh input counts as tracking loss. This sample trusts browser measurements. It cannot detect a client that fabricates eye data.

See [the regional deployment](../../infra/README.md) for startup, costs and release commands.
