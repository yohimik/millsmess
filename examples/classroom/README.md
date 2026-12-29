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
- The teacher leaving ends the lesson. There is no recording or persistent history.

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
