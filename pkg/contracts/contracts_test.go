package contracts

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestCatalogExamples(t *testing.T) {
	for name, typed := range exampleTypes {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile("../../eventcatalog/contracts/examples/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(typed); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(typed)
			if err != nil {
				t.Fatal(err)
			}
			var want, got any
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(want, got) {
				t.Errorf("wire value changed after round trip: %s", encoded)
			}
		})
	}
}

func TestCounterAndOptionalFields(t *testing.T) {
	var moved SessionMoved
	moved.OwnerEpoch = "9007199254740993"
	encoded, err := json.Marshal(moved)
	if err != nil {
		t.Fatal(err)
	}
	var restored SessionMoved
	if err := json.Unmarshal(encoded, &restored); err != nil || restored.OwnerEpoch != moved.OwnerEpoch {
		t.Fatalf("epoch did not round trip: %v", err)
	}
	zero := int64(0)
	player := SessionPlayer{Seat: &zero}
	encoded, err = json.Marshal(player)
	if err != nil || !bytes.Contains(encoded, []byte(`"seat":0`)) || bytes.Contains(encoded, []byte("viewerIndex")) {
		t.Fatalf("zero seat and absent viewer index must remain distinct: %s (%v)", encoded, err)
	}
}

func TestAlternateActions(t *testing.T) {
	for _, test := range []struct {
		raw   string
		value any
	}{
		{`{"sessionId":"s","roomId":"r","playerId":"p","connectionId":"c","controlGeneration":"1","action":"leave","reason":"blocked"}`, &SyncRoomMemberData{}},
		{`{"candidates":[{"candidate":"example","sdpMLineIndex":0}]}`, &MediaCandidatesData{}},
		{`{"action":"unpublish","trackId":"t"}`, &SetTrackPublicationData{}},
		{`{"action":"removed","trackId":"t","reason":"ended"}`, &TrackChangedData{}},
	} {
		if err := json.Unmarshal([]byte(test.raw), test.value); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(test.value)
		if err != nil {
			t.Fatal(err)
		}
		var want, got map[string]any
		if err := json.Unmarshal([]byte(test.raw), &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%T lost variant data or injected absent fields: %s", test.value, raw)
		}
	}
}

func TestDispatchNames(t *testing.T) {
	for name := range exampleTypes {
		raw, err := os.ReadFile("../../eventcatalog/contracts/examples/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var msg struct{ Type, Kind, OperationName string }
		if err = json.Unmarshal(raw, &msg); err != nil {
			t.Fatal(err)
		}
		tag := msg.Type
		if tag == "" {
			tag = msg.Kind
		}
		if msg.OperationName == "IssueGuestToken" {
			tag = MessageTypeIssueGuestToken
		}
		if MessageSchemaID(tag) != name || MessageSchemaID(name) != "" {
			t.Fatal(name, tag)
		}
	}
	if SocketKind(MessageTypePlaceSession) != "" || SocketKind(MessageTypeConnect) != "control" || SocketKind(MessageTypeStateUpdate) != "frame" {
		t.Fatal("invalid public routing")
	}
}

func TestDistinctIdentifiers(t *testing.T) {
	var room Room
	var member SyncRoomMemberData
	var presence ReportPresenceData
	var track TrackChangedData
	var message PlaceSession
	ids := []any{room.ProfileID, room.RoomID, room.RegionID, room.GameID, member.PlayerID, member.ConnectionID, member.SessionID, presence.SocketID, track.TrackID, message.MessageID, message.CorrelationID, message.Data.EngineID}
	seen := make(map[reflect.Type]bool)
	for _, value := range ids {
		typ := reflect.TypeOf(value)
		if typ.Kind() != reflect.String || typ.PkgPath() == "" || seen[typ] {
			t.Fatalf("expected a distinct named identifier, got %v", typ)
		}
		seen[typ] = true
	}
	var _ ProfileID = room.OwnerProfileID
	var _ RoomID = member.RoomID
	var _ []RoomID = presence.RoomIDs
	var _ *PlayerID = presence.PlayerID
	var _ *SessionID = room.SessionID
	var _ MessageID = (AttachAckData{}).RequestID
}

func TestYarQLTags(t *testing.T) {
	for _, test := range []struct {
		value           any
		field, json, gq string
	}{
		{GuestAccess{}, "PlayerID", "playerId", "playerId,id"},
		{MemberAccess{}, "PlayerID", "playerId", "playerId,id"},
		{AttachData{}, "ClientBuild", "clientBuild", "clientBuild,id"},
		{ReportPresenceData{}, "PlayerID", "playerId,omitempty", "playerId,id"},
		{ReportPresenceData{}, "RoomIDs", "roomIds", "roomIds"},
		{ListRoomsData{}, "Cursor", "cursor,omitempty", "cursor"},
		{SignInProof{}, "Assertion", "assertion,omitempty", "assertion"},
		{RegisterMemberArgs{}, "GuestToken", "guestToken,omitempty", "guestToken"},
	} {
		f, ok := reflect.TypeOf(test.value).FieldByName(test.field)
		if !ok || f.Tag.Get("json") != test.json || f.Tag.Get("gq") != test.gq {
			t.Errorf("%T.%s has unexpected tags %s", test.value, test.field, f.Tag)
		}
	}
}
