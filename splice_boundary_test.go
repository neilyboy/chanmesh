package main

import (
	"bytes"
	"testing"
)

func TestSpliceTrackStartAcrossReads(t *testing.T) {
	packet := func(pid int, start bool, marker byte) []byte {
		p := bytes.Repeat([]byte{marker}, tsPacket)
		p[0], p[1], p[2], p[3] = 0x47, byte(pid>>8), byte(pid), 0x10
		if start {
			p[1] |= 0x40
		}
		return p
	}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	pat := packet(0, true, 1)
	video := packet(256, true, 2)
	audio := packet(257, true, 3)
	tail := packet(257, false, 4)
	null := packet(8191, false, 5)
	splice := tsSplice{waitPAT: true}
	if got := splice.packets(join(video, tail)); len(got) != 0 {
		t.Fatal("data before PAT")
	}
	input := join(pat, tail, video, tail, null)
	original := bytes.Clone(input)
	got := splice.packets(input)
	if !bytes.Equal(input, original) || len(got) != 5*tsPacket || !bytes.Equal(got[tsPacket:2*tsPacket], pat) || !bytes.Equal(got[3*tsPacket:], join(video, null)) {
		t.Fatal("partial audio crossed a track boundary or shared input changed")
	}
	bad := bytes.Clone(audio)
	bad[1] |= 0x80
	empty := bytes.Clone(audio)
	empty[3] = 0x30
	empty[4] = 183
	adaptation := bytes.Clone(audio)
	adaptation[3] = 0x20
	if got := splice.packets(join(tail, bad, empty, adaptation)); len(got) != 0 {
		t.Fatal("invalid track start")
	}
	got = splice.packets(join(audio, tail))
	if len(got) != 3*tsPacket || got[5] != 0x80 || !bytes.Equal(got[tsPacket:], join(audio, tail)) {
		t.Fatal("audio failed to resume at start")
	}
	if got := splice.packets(tail); !bytes.Equal(got, tail) {
		t.Fatal("valid continuation lost")
	}
}
