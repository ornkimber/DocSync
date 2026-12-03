package protocol

import (
	"bytes"
	"encoding/binary"
	"io"
	"reflect"
	"testing"
)

func TestFraming(t *testing.T) {
	var b bytes.Buffer
	r := Request{V: 1, ID: "a", ClientID: "b", Type: "poll"}
	if err := WriteFrame(&b, r, MaxRequest); err != nil {
		t.Fatal(err)
	}
	body, err := ReadFrame(&b, MaxRequest)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeRequest(body)
	if err != nil || !reflect.DeepEqual(got, r) {
		t.Fatalf("%+v %v", got, err)
	}
}
func TestOriginGrantsSurviveHostForwarding(t *testing.T) {
	for _, origins := range [][]string{nil, {}, {"https://docs.example.org"}} {
		input := Request{V: Version, ID: "poll", ClientID: "extension", Type: "poll", Origins: origins}
		var pipe bytes.Buffer
		if err := WriteFrame(&pipe, input, MaxRequest); err != nil {
			t.Fatal(err)
		}
		body, err := ReadFrame(&pipe, MaxRequest)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeRequest(body)
		if err != nil || !reflect.DeepEqual(got.Origins, origins) {
			t.Fatalf("grants changed: %#v %v", got.Origins, err)
		}
	}
}

func TestSectionCapabilitiesAndDiscoverySurviveForwarding(t *testing.T) {
	requests := []Request{
		{V: Version, ID: "poll", ClientID: "worker", Type: "poll", Origins: []string{}, BrowserID: "browser-installation", SupportsSections: true},
		{V: Version, ID: "result", ClientID: "worker", Type: "result", BrowserID: "browser-installation", JobID: "job", LeaseToken: "lease", Result: &Result{OK: true, URL: "https://docs.example.com/", DiscoveredURLs: []string{"https://docs.example.com/guide"}}},
	}
	for _, input := range requests {
		var pipe bytes.Buffer
		if err := WriteFrame(&pipe, input, MaxRequest); err != nil {
			t.Fatal(err)
		}
		body, err := ReadFrame(&pipe, MaxRequest)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeRequest(body)
		if err != nil || !reflect.DeepEqual(input, got) {
			t.Fatalf("section wire data changed: %#v %v", got, err)
		}
	}
	for _, body := range []string{
		`{"v":1,"id":"x","client_id":"worker","type":"poll","supports_sections":true,"origins":[]}`,
		`{"v":1,"id":"x","client_id":"worker","type":"poll","supports_sections":true,"browser_id":"browser-installation"}`,
		`{"v":1,"id":"x","client_id":"worker","type":"poll","supports_sections":true,"origins":[],"browser_id":"short"}`,
		`{"v":1,"id":"x","client_id":"worker","type":"heartbeat","supports_sections":true,"origins":[],"browser_id":"browser-installation"}`,
	} {
		if _, err := DecodeRequest([]byte(body)); err == nil {
			t.Fatalf("accepted invalid section capability envelope: %s", body)
		}
	}
}
func TestRejectFrames(t *testing.T) {
	for _, size := range []uint32{0, MaxRequest + 1, 0xffffffff} {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], size)
		if _, err := ReadFrame(bytes.NewReader(b[:]), MaxRequest); err == nil {
			t.Fatal("accepted oversized/empty frame")
		}
	}
	if _, err := ReadFrame(bytes.NewReader([]byte{5, 0, 0, 0, 1}), MaxRequest); err != io.ErrUnexpectedEOF {
		t.Fatalf("truncated frame: %v", err)
	}
	for _, body := range []string{`{}`, `{"v":2,"id":"x","client_id":"x","type":"poll"}`, `{"v":1,"id":"x","client_id":"x","type":"poll","evil":1}`, `{"v":1,"id":"x","client_id":"x","type":"poll"} {}`, `{"v":1,"id":"x","client_id":"x","type":"result"}`} {
		if _, err := DecodeRequest([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
func FuzzDecodeRequest(f *testing.F) {
	f.Add([]byte(`{"v":1,"id":"x","client_id":"x","type":"poll"}`))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = DecodeRequest(b) })
}
