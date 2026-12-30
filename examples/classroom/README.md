# Chalkroom

[Chalkroom](https://classroom.millsmess.dev/) is a live classroom built on the four standard services. The [game](main.go) registers a session with Engine. The [TypeScript client](classroom.ts) uses Notary for a guest token and the regional Socket for Inspector admission, attachment and WebRTC signaling.

## Try it locally

After the [workspace setup](../../README.md), run this command from the repository root.

```sh
dispat run play --package classroom --since all
```

Open [Chalkroom](http://127.0.0.1:8092/), enter a name, select **US** or **Europe** and create a classroom. Each local region has its own Socket, Inspector and Engine worker. They run in a single process on your computer. An invitation selects the original region automatically. Use **Copy invite link** and open the link in another tab. The first participant is the teacher. Everyone joining by invitation is a student. The local URL works on the same machine. A remote deployment needs HTTPS and reachable ICE ports.

- Microphones and cameras start off. Click **Lock mic** or **Lock camera** to stop a student's stream and prevent reactivation. Unlocking leaves capture off until that student turns it on.
- Choose **New room**, name the room and use a student's room selector to move them. The teacher visits one room at a time using the top selector. Teachers retain administrative controls for all students.
- Each room has a separate board. The teacher can draw, clear that board and grant or revoke drawing access for individual students. Choose a color and marker width, then drag with a mouse, pen or finger.
- The teacher leaving ends the lesson. The deployed sample uses [session recording](#record-a-lesson).

## Record a lesson

The deployed Classroom asks participants to acknowledge recording before entering. Local recording is off by default. Inform participants and obtain the necessary permission before enabling it. Only Engine reads `MILLSMESS_RECORDING_CONFIG`, a path to a JSON file. Restart Engine to apply changes. Traceless mode refuses enabled recording. Library users can pass `engine.Config.Recording` directly.

A recording includes active main-room cameras and microphones, subject to the classroom locks. Breakout media, whiteboards, display names, raw commands and private events stay out of the archive. The teacher leaving stops media capture. Engine finalizes history after the session closes and its last connection detaches, or when Engine drains. The `/roomid/sessionid/history.json` file records joins, departures, Engine moves, timestamps, checksums and successful media keys. A lesson without media still has history.

Engine encrypts media and history by default. Set `"encryption": false` in the recording configuration to skip the MME1 envelope and omit `wrapKey`. This works with either storage driver and with or without FFmpeg. Anyone with object read access can then open new media and history. Keep storage private. A missing key never disables encryption automatically.

### Local setup

From the repository root, create a private directory outside the web root and generate a key pair. Keep the private key offline in a deployment. Engine needs only the RSA public key.

```sh
export RECORDING_DIR="$(mktemp -d)"
mkdir "$RECORDING_DIR/config" "$RECORDING_DIR/us" "$RECORDING_DIR/eu"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "$RECORDING_DIR/private.pem"
openssl pkey -in "$RECORDING_DIR/private.pem" -pubout -out "$RECORDING_DIR/config/public.pem"
export MILLSMESS_RECORDING_CONFIG="$RECORDING_DIR/local.json"
jq --arg dir "$RECORDING_DIR" '.root=$dir+"/local" | .wrapKey=$dir+"/config/public.pem"' \
  examples/classroom/recording.example.json > "$MILLSMESS_RECORDING_CONFIG"
MILLSMESS_MODE=standard dispat run play --package classroom --since all
```

For Compose, copy [the filesystem configuration](recording.example.json) to both `$RECORDING_DIR/config/us.json` and `$RECORDING_DIR/config/eu.json`. Grant the Engine UID 65532 read access to the configuration and write access to its regional output directory. Use the [recording overlay](compose.recording.yaml) after building the images.

```sh
docker compose -f examples/classroom/compose.yaml -f examples/classroom/compose.recording.yaml up -d --wait
```

### Cloud storage and formats

Use [the Google Cloud Storage example](recording.gcs.example.json) for a private regional bucket. Replace the bucket name and set `wrapKey` to the mounted public key. Supply Application Default Credentials through the Engine workload identity with object creation and read access for retry verification. Use separate buckets per region and set lifecycle policies for media and metadata. No storage credentials belong in the browser. The [deployed configuration](../../infra/recordings.tf) uses regional private buckets and sets `encryption` to false in both the US and EU, with lifecycle deletion of MP4 files after seven days and history after 30 days.

Set `eventTopic` to a private topic on the configured Engine queue driver to publish [ready](../../eventcatalog/events/RecordingReady/index.mdx) and [failed](../../eventcatalog/events/RecordingFailed/index.mdx) notifications. A successful save publishes one ready event per final media file. The `encrypted` field is false for directly playable files. Treat a missing field as true. Failure reports include a stage and a reason code. The API topic is optional and has no built-in subscriber. Delivery is best effort with two retries and a stable message ID.

The default key is `/{roomid}/{sessionid}/{userid}/{playerid}-{startTime}.{container}`. The current credential maps both IDs to the authenticated player. `startTime` is Unix time in nanoseconds. Use `{kind}` for `audio`, `video` or combined `media`. A custom path must include `{startTime}` and `{container}`. For example, `/lessons/{sessionid}/{kind}/{playerid}-{startTime}.{container}` groups files by type. The leading slash refers to the bucket or directory root.

| Pion codec | Native container or stream |
| --- | --- |
| opus | ogg |
| pcmu, pcma, g722 | mulaw, alaw, g722 respectively |
| vp8, vp9, av1 | ivf |
| h264, h265 | h264, h265 respectively |

Choose codecs that participants can offer and receive. The native writers store each track separately. Any codec also supports `rtpdump` for packet archives. Omit the `ffmpeg` object for native output. With FFmpeg installed, set `container` to `mp4`, `webm` or `mkv`, `audioCodec` to `aac`, `libopus` or `copy`, and `videoCodec` to `libx264`, `libx265`, `libvpx`, `libvpx-vp9`, `libaom-av1` or `copy`. Choose compatible encoders from your build. Omit both dimensions for source resolution or supply an even width and height for re-encoding. FFmpeg combines available tracks from one publisher through local pipes. It cannot use packet dumps.

The GCS example sets `ffmpeg.blackFrameRate` to 15. The recording shows black while the camera is off, including before the first picture, between camera runs and after the last picture. A microphone-only recording has a black video track. Audio continues throughout each camera change. When video keeps running and the microphone stops, the transcoded Opus recording fills the interval with silence. Resuming the microphone keeps later speech aligned with the video. Use 1–60 frames per second with IVF input, an explicit width and height and a video encoder. Omit this setting or use zero to encode only the available tracks.

Each session queues up to 1,024 packets by default. Two workers share a 16-part upload queue. Parts rotate after 60 seconds or 16 MiB of incoming RTP. Engine bounds staged RTP at 512 MiB and retries uploads with identical ciphertext up to twice. Lost work marks the history partial. In-memory staging cannot survive a crash. The sample has no recovery sweeper, history database or public playback endpoint.

### Play a Cloud Console download

New US and EU Classroom recordings download as ordinary MP4 files. Open them directly in a media player. Download `history.json` as ordinary JSON. The player needs no keys or conversion.

Older recordings and recordings made with encryption enabled still have the MME1 header even when the filename ends in `.mp4`. Use the following steps only for those files.

Keep the filename assigned by the Google Cloud console. From the repository root, use an account with KMS decrypt access for the recording region and run the following command with the downloaded file.

```sh
go run ./examples/classroom/archive --export "$HOME/Downloads/ROOM_SESSION_USER_PLAYER-START.mp4"
```

The reader recovers the original object path and region from the default Classroom filename, including a browser duplicate suffix such as ` (1)`. It writes a private `.playable.mp4` next to the original. Supply an optional second path to choose the output file. Existing files are never overwritten. Protect the unencrypted copy and remove it when finished.

For renamed files or downloads that preserve the bucket hierarchy, use the original object key with the reader below.

### Inspect an archive

These instructions apply to encrypted recordings.

For the deployed site, an authorized operator with object read and KMS decrypt access can use `kms:us` or `kms:eu` with the [reader](archive/main.go). The reader passes only the wrapped recording key to gcloud. Use a private working directory and remove plaintext when finished.

```sh
umask 077
mkdir -p "$RECORDING_DIR/ROOM/SESSION"
gcloud storage cp -r gs://millsmess-classroom-recordings-us/ROOM/SESSION "$RECORDING_DIR/ROOM/"
go run ./examples/classroom/archive kms:us "$RECORDING_DIR" /ROOM/SESSION/history.json | jq
go run ./examples/classroom/archive kms:us "$RECORDING_DIR" /ROOM/SESSION/USER/PLAYER-START.mp4 > lesson.mp4
```

Use the offline [reader](archive/main.go) on a trusted machine. Supply a PKCS#8 RSA private key, a local directory and the exact logical key including its leading slash. For cloud storage, download the objects into that directory preserving their relative paths. The reader authenticates the key and ciphertext before writing plaintext to stdout. Replace the sample IDs and use a `Parts[].Key` from the manifest for media.

```sh
umask 077
go run ./examples/classroom/archive "$RECORDING_DIR/private.pem" "$RECORDING_DIR/local" /ROOM/SESSION/history.json | jq
go run ./examples/classroom/archive "$RECORDING_DIR/private.pem" "$RECORDING_DIR/local" /ROOM/SESSION/USER/PLAYER-START.ivf > lesson.ivf
```

## Private session events

Engine builds the recipient list from authenticated attachments and the session's current team assignments. The game receives an Engine-owned dispatcher for the duration of `Flush`. The second argument selects reliable ordered delivery when true and unordered delivery without retransmits when false.

```go
out.Player(m.ID, true, rosterChunk)
b.state.Publish(out, session.TeamID(b.name))
```

An empty team has no recipients. Moves invalidate pending roster data and immediately change the media policy. The client also closes subscriptions that no longer belong to its room or video page. The media relay checks existing receivers even if the client ignores a lock.

Drawing is [session collection state](../../pkg/session/collection.go). The [same rule](rules.go) runs natively and in [TinyGo WebAssembly](public/classroom.wasm). The browser uses `WasmSessionRunner.collection` to predict each input before the next network frame. The canvas renders confirmed changes and the remaining local predictions. Each 12-byte input contains color, width and two normalized points. Unordered WebRTC carries a sliding window of pending inputs. Engine sends team deltas and reliable player-specific confirmations. A room change or clear resets the state version.

## Capacity

Both the game profile and room settings specify `maxPlayers: 0`. There is no configured participant ceiling. Positive game limits still apply to other games. Each participant can receive at most ten remote videos per page, plus their own local preview. Audio from the same room continues across pages.

A session still runs on one Engine. CPU, memory, bandwidth and browser limits matter. Each active speaker needs a connection to each listener in their room. Roster chunks and board history consume memory, and **Clear board** frees the current room’s strokes.

## Two regional stacks

The [Compose project](compose.yaml) uses a shared Notary and Kafka, and one Socket, Inspector, Engine and Redis per region. Build matching local service images until the published candidates include open admission. Compose builds only the game.

```sh
dispat run build --package notary,inspector,socket --since all
export MME_NOTARY_IMAGE=millsmess/notary:local
export MME_INSPECTOR_IMAGE=millsmess/inspector:local
export MME_SOCKET_IMAGE=millsmess/socket:local
dispat run test:integration --package classroom --since all
dispat run frontend --package classroom --since all
```

Create a lesson in the [US](http://127.0.0.1:5175/?region=us) or [Europe](http://127.0.0.1:5175/?region=eu). Invitations route by room ID. The [integration test](../../tests/integration/classroom_test.go) checks guest admission, private rosters, live ink, reliable delivery and breakout moves through both gateways. Stop the stack with `dispat run stop --package classroom --since all`.
