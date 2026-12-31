package protocol

import (
	"bytes"
	"errors"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	orig := &Message{
		Header: MessageHeader{
			Magic:    0x55AA,
			MsgType:  3,
			Uid:      0x1122334455667788,
			Sequence: 0xDEADBEEF,
		},
		Body: []byte{1, 2, 3, 4, 5},
	}
	pkt, err := Encode(orig)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if len(pkt) != HeaderSize+len(orig.Body) {
		t.Fatalf("packet len = %d, want %d", len(pkt), HeaderSize+len(orig.Body))
	}

	got, err := Decode(pkt, 0)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.Header != orig.Header {
		t.Fatalf("header = %+v, want %+v", got.Header, orig.Header)
	}
	if !bytes.Equal(got.Body, orig.Body) {
		t.Fatalf("body = %v, want %v", got.Body, orig.Body)
	}

	// Decode 返回的 Body 必须是独立拷贝
	got.Body[0] = 99
	if pkt[HeaderSize] != 1 {
		t.Fatalf("Decode body aliases packet buffer")
	}
}

func TestWireLayoutBigEndian(t *testing.T) {
	h := MessageHeader{Magic: 0x1234, MsgType: 0x56, Uid: 0x0102030405060708, Sequence: 0x0A0B0C0D}
	pkt, err := Encode(&Message{Header: h})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := []byte{
		0x12, 0x34, // Magic
		0x56,                                           // MsgType
		0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, // Uid
		0x0A, 0x0B, 0x0C, 0x0D, // Sequence
	}
	if !bytes.Equal(pkt, want) {
		t.Fatalf("wire = % X, want % X", pkt, want)
	}
	if len(pkt) != 15 {
		t.Fatalf("header size = %d, want 15", len(pkt))
	}
}

func TestDecodeErrors(t *testing.T) {
	if _, err := Decode(make([]byte, HeaderSize-1), 0); !errors.Is(err, ErrPacketTooShort) {
		t.Fatalf("short packet err = %v, want ErrPacketTooShort", err)
	}
	pkt := make([]byte, HeaderSize+11)
	if _, err := Decode(pkt, 10); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("large body err = %v, want ErrBodyTooLarge", err)
	}
	if _, err := Encode(nil); !errors.Is(err, ErrNilMessage) {
		t.Fatalf("nil message err = %v, want ErrNilMessage", err)
	}
}

func TestEmptyBody(t *testing.T) {
	pkt, err := Encode(&Message{Header: MessageHeader{Magic: 1, MsgType: 2, Uid: 3, Sequence: 4}})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	msg, err := Decode(pkt, 0)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(msg.Body) != 0 {
		t.Fatalf("body len = %d, want 0", len(msg.Body))
	}
}
