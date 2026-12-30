One Engine holds a session lease at a time. The owner verifies the committed saga, ticket and epoch before attaching a player. It runs the game in RAM, applies accepted inputs at tick boundaries and sends state at the negotiated rate.

## Capacity and recovery

Set `engine.maxSessions` with `MILLSMESS_ENGINE_MAX_SESSIONS` at startup. The default is 64 for small and 256 for medium. Large requires a measured limit. Count one slot per allocation or reservation, including sessions awaiting their first attachment. Recheck the ceiling before accepting a new session or a move. A retry or another seat in an existing session uses no extra slot. Release the slot when the allocation ends, expires or moves away.

Charge player and viewer growth, media fanout, memory and relay traffic. When capacity runs short, move a whole eligible session. Recheck the target reservation before freezing. A superseded owner stops writing. After a crash an adopter restores committed state under a newer epoch.

## Media

Enforce the mute matrix and visibility before forwarding media. WebRTC uses RTP. For clients without RTP, the Engine exchanges two binary packet types even when the game uses JSON simulation. Each packet fits 1200 bytes including headers.

| Packet | Lane | Handling |
| --- | --- | --- |
| `AudioFrame` | Unreliable sequenced | Carry the track ID, codec timestamp and 20 ms of audio. On an ordered stream, keep only the newest queued frame per track. |
| `VideoChunk` | Reliable unordered | Identify the track, layer, frame, timestamp, keyframe flag and chunk index and count. Discard incomplete frames after the jitter window and request a keyframe. |

## Recording files

Engine reads `recording.enabled` at startup. It defaults to `false`. Changing it requires an Engine restart. Traceless mode rejects enabled recording. A room, game profile or placement call cannot change it.

Each session queues authorized RTP packets for Pion capture. Classroom records active, unlocked main-room sources. Breakouts, display names and board contents stay private. Native output defaults to VP8 in IVF and Opus in Ogg. The optional FFmpeg pipe combines one publisher’s tracks, changes codecs or scales video on a bounded worker pool.

The upload queue sends parts to Google Cloud Storage or a private directory. The default template produces `/roomid/sessionid/userid/playerid-startTime.container`. Engine uses UTC Unix nanoseconds for startTime. Retries reuse the same stored bytes. By default `recording.encryption` wraps media and history in MME1. With `false`, authorized readers can open the media and JSON directly. The `/roomid/sessionid/history.json` lists successful parts and a bounded join, leave and move timeline. Lost packets or failed uploads mark the session partial. Neither queue crosses a service boundary.

When `recording.eventTopic` is set, a separate bounded queue publishes `v1:recording.ready` with `encrypted` for each saved media object and `v1:recording.failed` for terminal failures. This private API topic has no bundled consumer. A history file never triggers a ready event.

Engine has no history database. The recovery database expires with the session. The four-service deployment offers no match listing, playback grants or recording management API.
