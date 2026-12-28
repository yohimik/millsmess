Inspector controls regional rooms and coordinates Engine placement and migration. Socket reports a verified player ID and expiry on its private placement channel. Inspector returns the regional generation. It never receives the bearer token.

## Room identifiers

Inspector mints a ten-character room ID by default. Use two stable region digits (`00` US, `01` Europe) followed immediately by eight uppercase Base32 characters. Retry collisions. Keep the full ID in messages, storage and links such as `/01ABCDEFGH`. A changed default region never changes an invitation. Always verify admission separately.

## Admission

A read observes an authorized view. A write requires a separate grant. The room owner is the guest who created the room. Joining a room gives a guest a room role. The owner can change a participant’s role through `SetRoomRole`, which affects only that room.

Reserve quota against the verified guest across regions. Publish player work under a lock, write room membership, commit the saga and only then return a ticket. If publishing fails, create no membership. Retry with the same message ID and idempotency key.

A room block ends with the room.

## Ownership

Choose a compatible Engine in the room’s region. Skip targets whose live and reserved sessions have reached the registered `engine.maxSessions` ceiling. Keep this check separate from seat and resource budgets. Check the current epoch before accepting a move or terminal result. When a growing session cannot fit anywhere, preserve existing seats and refuse new admissions with `capacity-exhausted`.
