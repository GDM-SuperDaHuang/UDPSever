package inputwire

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"udpGo/protobuf/pbGo"
)

func checkAgainstProtobuf(t *testing.T, data []byte, got Request) {
	t.Helper()
	var want pbGo.InputReq
	if err := proto.Unmarshal(data, &want); err != nil {
		t.Fatalf("accepted invalid message %x: %v", data, err)
	}
	if got.MatchID != want.MatchID || got.RecoverFrom != want.RecoverFrom || got.Count != len(want.Inputs) {
		t.Fatalf("mismatch for %x: %+v vs %v", data, got, &want)
	}
	for i, f := range want.Inputs {
		if got.Frames[i] != (Frame{Number: f.Frame, Input: f.Input}) {
			t.Fatalf("mismatch for input %d of %x", i, data)
		}
	}
}

func TestParse(t *testing.T) {
	req := &pbGo.InputReq{MatchID: ^uint32(0), RecoverFrom: 987}
	for n := 0; n <= MaxFrames+1; n++ {
		data, err := proto.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := Parse(data)
		if ok != (n <= MaxFrames) {
			t.Fatalf("unexpected result for %d frames", n)
		}
		if ok {
			checkAgainstProtobuf(t, data, got)
		}
		req.Inputs = append(req.Inputs, &pbGo.FrameInput{Frame: 1025 - uint32(n), Input: uint32(n) * 32})
	}
	for _, data := range [][]byte{{8, 1, 34, 4, 8, 3, 16, 0}, {8, 1, 34, 2, 8, 3}} {
		got, ok := Parse(data)
		if !ok {
			t.Fatalf("missed common input: %x", data)
		}
		checkAgainstProtobuf(t, data, got)
	}
	for _, data := range [][]byte{{8, 1, 34, 5, 8, 1}, {8, 1, 16, 128}, {8, 1, 34, 3, 8, 3, 16}, {8, 1, 24, 1}, {8, 1, 8, 2}} {
		if _, ok := Parse(data); ok {
			t.Fatalf("expected protobuf fallback: %x", data)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte{8, 1, 34, 4, 8, 3, 16, 0})
	f.Add([]byte{8, 1, 16, 9, 34, 2, 8, 3})
	f.Fuzz(func(t *testing.T, data []byte) {
		if got, ok := Parse(data); ok {
			checkAgainstProtobuf(t, data, got)
		}
	})
}
