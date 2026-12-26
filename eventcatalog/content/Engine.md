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

A background worker uploads encrypted audio, video and permitted gameplay event batches to `/roomid/sessionid/userid/index.format`. One metadata object per session preserves upload indexes and checksums across moves. Storage delays never block simulation. Capture adds no client notification or gameplay event.

Engine has no history database. The recovery database expires with the session. The three-service deployment offers no match listing, playback grants or recording management API.
