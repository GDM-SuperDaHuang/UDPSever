// Package inputwire decodes the frequent, bounded InputReq layout sent by the game.
// Callers fall back to the generated protobuf decoder for any other layout.
package inputwire

import "google.golang.org/protobuf/encoding/protowire"

const MaxFrames = 16

type Frame struct {
	Number, Input uint32
}

type Request struct {
	MatchID, RecoverFrom uint32
	Frames               [MaxFrames]Frame
	Count                int
}

// readUint consumes a single one-byte tag and a uint32, leaving data alone on failure.
func readUint(data *[]byte, tag byte, out *uint32) bool {
	b := *data
	if len(b) == 0 || b[0] != tag {
		return false
	}
	n, size := protowire.ConsumeVarint(b[1:])
	if size < 0 || n > 1<<32-1 {
		return false
	}
	*out, *data = uint32(n), b[1+size:]
	return true
}

// Parse recognizes only match ID, optional recovery frame and ordered FrameInput fields.
// Unknown fields, reordered tags, large requests and malformed data take the normal path.
func Parse(data []byte) (req Request, ok bool) {
	if !readUint(&data, 1<<3, &req.MatchID) {
		return req, false
	}
	readUint(&data, 2<<3, &req.RecoverFrom)
	for len(data) != 0 {
		if req.Count == MaxFrames || data[0] != 4<<3|2 {
			return req, false
		}
		part, n := protowire.ConsumeBytes(data[1:])
		if n < 0 {
			return req, false
		}
		f := &req.Frames[req.Count]
		if !readUint(&part, 1<<3, &f.Number) {
			return req, false
		}
		readUint(&part, 2<<3, &f.Input) // proto3 may omit zero
		if len(part) != 0 {
			return req, false
		}
		req.Count++
		data = data[n+1:]
	}
	return req, true
}
